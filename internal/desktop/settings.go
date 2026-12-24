package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type settings struct {
	Directories    []string
	Minutes        int
	Mirror         bool
	SharedDesktops bool
	Hotkeys        shortcuts
}

type shortcut struct {
	Modifiers uint32
	Key       uint32
}
type shortcuts struct {
	Next, Previous                   shortcut
	Left, Right, Safe, Restore, Lock shortcut
	Disabled                         bool
}

func (keys shortcuts) effective() shortcuts {
	if keys.Next.Key == 0 && keys.Previous.Key == 0 {
		keys.Next = shortcut{10, 'N'}
		keys.Previous = shortcut{10, 'P'}
	}
	return keys
}

func (s settings) validate() error {
	if len(s.Directories) == 0 {
		return errors.New("请至少添加一个图片文件夹。")
	}
	for _, dir := range s.Directories {
		if privateInput(dir) != nil {
			return errLocalOnly
		}
		if !filepath.IsAbs(dir) || strings.ContainsRune(dir, 0) {
			return errors.New("请输入图片文件夹的完整路径。")
		}
	}
	if s.Minutes < 1 || s.Minutes > 1440 {
		return errors.New("换图间隔应为 1 到 1440 之间的整数，单位为分钟。")
	}
	return nil
}

func configPath() (string, error) {
	base, err := dataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "settings.json"), nil
}

func initialDirectory() string {
	if home, e := os.UserHomeDir(); e == nil && filepath.IsAbs(home) {
		return filepath.Join(home, "Pictures")
	}
	return "C:\\Users\\Public\\Pictures"
}

func readSettings() (settings, error) {
	defaults := settings{Directories: []string{initialDirectory()}, Minutes: 5}
	path, err := configPath()
	if err != nil {
		return defaults, err
	}
	data, err := privacyReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return defaults, nil
	}
	if err != nil {
		return defaults, err
	}
	s, err := decodeSettings(data)
	if err != nil {
		return defaults, err
	}
	return s, nil
}

func decodeSettings(data []byte) (settings, error) {
	var saved struct {
		settings
		Directory string // Single-folder format used by earlier releases.
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		return settings{}, err
	}
	s := saved.settings
	if len(s.Directories) == 0 && saved.Directory != "" {
		s.Directories = []string{saved.Directory}
	}
	s.Directories = uniquePaths(s.Directories)
	return s, s.validate()
}

func (s settings) save() error {
	if err := s.validate(); err != nil {
		return err
	}
	path, err := configPath()
	if err != nil {
		return err
	}
	return atomicJSON(path, s)
}

// Each mode keeps its own shuffled queue. Re-scan at round boundaries.
type playlist struct {
	deck             *rotationPool
	rounds           rotationRounds
	dirs             []string
	locks            map[int]string
	queue            []string
	seed             []string // Validated photos while the initial catalog is indexing.
	last             string
	shown, pending   photoSet
	future           []photoSet // Reserved groups after pending, in playback order.
	history, forward []photoSet
}

func newPlaylist(s settings) (*playlist, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	files, err := queueFor(s.Directories, "")
	if err != nil {
		return nil, err
	}

	return &playlist{dirs: s.Directories, queue: files}, nil
}

func (p *playlist) refill() ([]string, error) {
	if len(p.seed) == 0 {
		return queueFor(p.dirs, p.last)
	}
	paths := append([]string(nil), p.seed...)
	shuffle(paths, p.last)
	return paths, nil
}
func (p *playlist) ensureQueue() error {
	if len(p.queue) == 0 {
		var err error
		p.queue, err = p.refill()
		if err != nil {
			return err
		}

	}
	return nil
}

func (p *playlist) next(show func(string) error) error {
	if err := p.ensureQueue(); err != nil {
		return err
	}
	var err error
	for len(p.queue) > 0 {
		path := p.queue[0]
		p.queue = p.queue[1:]
		if err = show(path); err == nil {
			p.last = path
			return nil
		}
	}
	return fmt.Errorf("本轮剩余的图片均无法显示：%w", err)
}
