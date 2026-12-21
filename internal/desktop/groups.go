package desktop

import (
	"errors"
	"os"
	"slices"
)

// A single history entry covers all monitors in left-to-right order.
type photoSet []string

func (p *playlist) reserve(count int) (photoSet, error) {
	if count > 0 && len(p.pending) == count {
		return p.pending, nil
	}
	if len(p.pending) != 0 {
		p.clearPending()
	}
	set, err := p.selectSet(count, p.locks)
	if err != nil {
		return nil, err
	}
	p.pending = set
	return set, nil
}

func (p *playlist) candidate(back bool, count int) (photoSet, error) {
	if back {
		if len(p.history) == 0 {
			return nil, errors.New("没有可回看的上一组壁纸。")
		}
		return p.history[len(p.history)-1], nil
	}
	if len(p.forward) > 0 {
		return p.forward[len(p.forward)-1], nil
	}
	return p.reserve(count)
}

func (p *playlist) discard(back bool) {
	if back {
		p.history = p.history[:len(p.history)-1]
	} else if len(p.forward) > 0 {
		p.forward = p.forward[:len(p.forward)-1]
	} else {
		p.pending = nil
		if len(p.future) > 0 {
			p.pending, p.future = p.future[0], p.future[1:]
		}
	}
}

// Preview and playback consult the exact same candidate. Failed updates
// never replace the current set or create spurious history entries.
func (p *playlist) visit(back, preview bool, count int, show func(photoSet) error) (photoSet, error) {
	p.cleanLocks(count)
	p.scoreReservations()
	limit := len(p.history) + len(p.forward) + len(p.future) + len(p.queue) + 2
	for range limit {
		paths, err := p.candidate(back, count)
		if err != nil {
			return nil, err
		}
		paths = p.constrain(paths)
		if !validSet(paths, count) || ((back || len(p.forward) > 0) && slices.Equal(paths, p.shown)) {
			p.discard(back)
			continue
		}
		if err = show(paths); err != nil {
			if !errors.Is(err, os.ErrNotExist) && !(catalogReady && slices.ContainsFunc(paths, mustSkip)) {
				return nil, err
			}
			// The persistent deck does not remove reserved photos. Discard
			// missing paths here so the next retry advances to a valid file.
			if rotationEnabled() {
				p.queue = slices.DeleteFunc(p.queue, func(path string) bool { return slices.Contains(paths, path) && mustSkip(path) })
				p.deck = nil
			}
			p.discard(back)
			continue
		}
		if !preview {
			p.discard(back)
			if back {
				if len(p.shown) > 0 && !slices.Equal(p.shown, paths) {
					p.forward = append(p.forward, p.shown)
				}
				p.shown = paths
				p.last = paths[0]
			} else {
				p.remember(paths)
			}
		}
		return paths, nil
	}
	return nil, errors.New("没有可用的壁纸，请检查图片目录。")
}
