package desktop

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	peopleSettingsFile95 = "profiles.dat"
	peopleBackupFile95   = "marks-backup.dat"
	peoplePrefix95       = "people95/"
)

type peopleTierKey struct{}

type personCard95 struct {
	Alias                 string
	Pinned                bool
	CoverDigest, CoverKey string
}
type peopleSettings95 struct {
	Tier               int // 0 balanced, 1 strict, 2 broad candidate review
	Cards              map[string]personCard95
	Rules              map[string]string // opaque album token -> private identity
	loaded, unreadable bool
}

func (s peopleSettings95) copy() peopleSettings95 {
	s.Cards = maps.Clone(s.Cards)
	s.Rules = maps.Clone(s.Rules)
	if s.Cards == nil {
		s.Cards = map[string]personCard95{}
	}
	if s.Rules == nil {
		s.Rules = map[string]string{}
	}
	return s
}

func peopleAccess95() bool {
	return people.mode != 0 && people.base != "" && localProtection.Load() && !privateMode() && !vaultLocked()
}

func peopleFile95(file string, dst any, write bool) error {
	dir := filepath.Join(people.base, peopleDir)
	path := filepath.Join(dir, file)
	if !peopleAccess95() || !privacyLocalPath(path) || file != peopleSettingsFile95 && file != peopleBackupFile95 {
		return errLocalOnly
	}
	if write {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	if _, err := os.Lstat(dir); err != nil {
		return err
	}
	if safeFolder(dir) != nil {
		return errLocalOnly
	}
	if write {
		raw, err := json.Marshal(dst)
		if err != nil {
			return err
		}
		defer clear(raw)
		if len(raw) > 64<<20 {
			return errPrivateData
		}
		return writePrivateBytes(path, raw, false)
	}
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Size() > 65<<20 {
		return errPrivateData
	}
	encrypted, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(encrypted, []byte(privateHeader)) {
		return errPrivateData
	}
	raw, err := unprotectLocal(encrypted[len(privateHeader):])
	if err != nil {
		return err
	}
	defer clear(raw)
	return json.Unmarshal(raw, dst)
}

func loadPeopleSettings95() {
	if !peopleAccess95() || people.settings95.loaded {
		return
	}
	var s peopleSettings95
	if e := peopleFile95(peopleSettingsFile95, &s, false); e != nil && !os.IsNotExist(e) || s.Tier < 0 || s.Tier > 2 {
		s = peopleSettings95{unreadable: true, Tier: 1}
	}
	s.loaded = true
	people.settings95 = s
}
func savePeopleSettings95(s peopleSettings95) error {
	if s.unreadable {
		return errPrivateData
	}
	if err := peopleFile95(peopleSettingsFile95, s, true); err != nil {
		return err
	}
	s.loaded = true
	people.settings95 = s
	return nil
}

// Owned by the UI thread. Only explicit positive edits enter this index.
// Never persist names or face data to albums.json. Resolve path and digest
// against the live catalog at consumption, even after a successful scan.
type personRef95 struct{ path, digest string }

var confirmed95 map[string][]personRef95
var facesByPath105 map[string][]personMember

func publishPeople95(rows []personMember) {
	confirmed95 = nil
	briefPending20 = nil
	facesByPath105 = nil
	if rows != nil && peopleAccess95() {
		confirmed95 = map[string][]personRef95{}
		facesByPath105 = map[string][]personMember{}
		for _, m := range rows {
			if personPending(m, "") {
				briefPending20 = append(briefPending20, personRef95{m.Path, m.Digest})
			}
			if m.Source != "手动" || m.Name == "" || m.Suggest != "" || strings.HasPrefix(m.Name, "单独 · ") || m.Digest == "" {
				continue
			}
			key := catKey(m.Path)
			facesByPath105[key] = append(facesByPath105[key], personMember{Name: m.Name, Digest: m.Digest, Area: m.Area})
			confirmed95[m.Name] = append(confirmed95[m.Name], personRef95{m.Path, m.Digest})
		}
	}
	// Clear queued photos synchronously on revocation, including per-screen feeds.
	dynamic := peopleAlbum95(playbackAlbum.source.Query)
	if dynamic || hasScreenAlbums() && len(people.settings95.Rules) > 0 {
		catalogVersion = 0
		if dynamic {
			albumMatchItems(catalogItems())
		}
		if hasScreenAlbums() {
			refreshScreenAlbums(catalogItems())
		}
		albumReconcile()
	}
}

func personPaths95(name string) []string {
	if !peopleAccess95() {
		return nil
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	var match string
	for candidate := range confirmed95 {
		if strings.EqualFold(name, candidate) || strings.EqualFold(name, people.settings95.Cards[candidate].Alias) {
			if match != "" {
				return nil
			}
			match = candidate
		}
	}
	return confirmedPaths95(match)
}

func confirmedPaths95(name string) []string {
	if name == "" || !peopleAccess95() {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, m := range confirmed95[name] {
		k := catKey(m.path)
		if !seen[k] && pathUnder(m.path, current.Directories) && personVisible(personMember{Path: m.path, Digest: m.digest}) {
			out = append(out, m.path)
			seen[k] = true
		}
	}
	return out
}
func peopleAlbum95(query string) bool { return strings.HasPrefix(query, peoplePrefix95) }
func peopleFilter95(query string, items []CatalogItem) []CatalogItem {
	paths := confirmedPaths95(people.settings95.Rules[query])
	if len(paths) == 0 {
		return nil
	}
	set := map[string]bool{}
	for _, path := range paths {
		set[catKey(path)] = true
	}
	var out []CatalogItem
	for _, r := range items {
		if !r.Broken && set[catKey(r.Path)] {
			out = append(out, r)
		}
	}
	return out
}

func (u *peopleUI) dynamic95(name string) error {
	paths := confirmedPaths95(name)
	if len(paths) == 0 {
		u.notice = iqText("请先确认该人物的照片，或等待扫描完成。", "Confirm photos or wait for indexing.")
		return nil
	}
	rev := u.revision
	title := iqText("动态选集 ", "Live picks ") + time.Now().Format("20060102-150405")
	if !albumConfirm(u.h, fmt.Sprintf(iqText("创建普通相册「%s」？\n\n仅包含手动确认的「%s」照片，当前 %d 张。新增确认自动加入，移出后不再入选。按姓名跟踪，改名后需重建。可能含同框人物。停用或清除人物数据后该来源将为空。", "Create %s from all manually confirmed photos of %s (%d now)? Membership follows this exact name. Photos may include others. Disabling or clearing People stops this source."), title, name, len(paths))) || peopleView != u || rev != u.revision || !slices.Equal(paths, confirmedPaths95(name)) {
		return nil
	}
	book, err := loadAlbums()
	if err != nil {
		return err
	}
	var token [16]byte
	if _, err = rand.Read(token[:]); err != nil {
		return err
	}
	a := album{Name: title, Query: fmt.Sprintf("%s%x", peoplePrefix95, token)}
	old := people.settings95
	next := old.copy()
	next.Rules[a.Query] = name
	if err = savePeopleSettings95(next); err != nil {
		return err
	}
	if err = book.save(-1, a); err != nil {
		_ = savePeopleSettings95(old)
		return err
	}
	u.notice = iqText("已创建，可在轮换来源或分屏设置中选择 · ", "Choose this album in sources or display settings · ") + title
	return nil
}
