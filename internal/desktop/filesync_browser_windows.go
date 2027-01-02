package desktop

import (
	"cmp"
	"context"
	"crypto/sha256"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
)

const remotePlacesFile = "remote-folders.json"

type remotePlaces struct{ Favorites, Recent []string }

func (e syncEndpoint) placeKey() string {
	// Scope bookmarks to a specific account and pinned host. No credentials
	// or server names are stored alongside the paths.
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join([]string{e.Protocol, strings.ToLower(e.Host), e.Port, e.User, e.Pin}, "\x00"))))
}
func (p *remotePlaces) save(e syncEndpoint) error {
	all := map[string]remotePlaces{}
	if err := readJSON(remotePlacesFile, &all); err != nil {
		return err
	}
	if all == nil {
		all = map[string]remotePlaces{}
	}
	all[e.placeKey()] = *p
	return atomicJSON(dataPath(remotePlacesFile), all)
}
func (p *remotePlaces) remember(dir string) {
	paths := append([]string{dir}, slices.DeleteFunc(p.Recent, func(v string) bool { return v == dir })...)
	p.Recent = paths[:min(5, len(paths))]
}
func remoteFolderName(name string) bool {
	return syncNameOK(name) && !strings.EqualFold(name, syncArchive) && !strings.HasPrefix(strings.ToLower(name), ".shijing-tmp-")
}
func remoteFolderPath(e syncEndpoint, raw string) (string, error) {
	if err := e.validate(raw); err != nil {
		return "", err
	}
	dir := path.Clean(raw)
	if dir != "/" {
		for _, name := range strings.Split(dir[1:], "/") {
			if !remoteFolderName(name) {
				return "", fmt.Errorf("请选用可同步的普通目录，避开内部备份和临时目录")
			}
		}
	}
	return dir, nil
}

type remoteFolder struct {
	name     string
	modified time.Time
}
type remoteListing struct {
	rows []remoteFolder
	at   time.Time
}
type remoteAction int

const (
	folderOpen remoteAction = iota
	folderExpand
	folderConfirm
	folderHistory
)

type remoteQuery struct {
	dir    string
	action remoteAction
	index  int
}
type remoteReply struct {
	remoteQuery
	remoteListing
	err error
}

// One worker owns the protocol connection for the whole browsing session.
// Cancelling a session closes the socket, including a blocked FTP data read.
type remoteReader struct {
	ctx      context.Context
	cancel   context.CancelFunc
	requests chan remoteQuery
	replies  chan remoteReply
}

func newRemoteReader(ctx context.Context, e syncEndpoint) *remoteReader {
	ctx, cancel := context.WithCancel(ctx)
	r := &remoteReader{ctx, cancel, make(chan remoteQuery, 1), make(chan remoteReply, 1)}
	go r.run(e)
	return r
}
func (r *remoteReader) run(e syncEndpoint) {
	var s *syncStore
	var stop context.CancelFunc
	closeStore := func() {
		if stop != nil {
			stop()
			stop = nil
		}
		if s != nil {
			s.close()
			s = nil
		}
	}
	defer closeStore()
	for {
		select {
		case <-r.ctx.Done():
			return
		case q := <-r.requests:
			res := remoteReply{remoteQuery: q}
			if _, res.err = remoteFolderPath(e, q.dir); res.err == nil {
				// Retry a read once on a stale, previously established connection.
				reused := s != nil
				for {
					var ctx context.Context
					if s == nil {
						ctx, stop = context.WithCancel(r.ctx)
					}
					timer := time.AfterFunc(30*time.Second, stop)
					if s == nil {
						s, res.err = openStore(ctx, e, "/")
					}
					if res.err == nil {
						var entries map[string]syncEntry
						entries, res.err = s.listEntries(strings.TrimPrefix(q.dir, "/"), true)
						if res.err == nil {
							res.at = time.Now()
							for _, v := range entries {
								res.rows = append(res.rows, remoteFolder{path.Base(v.Path), v.Time})
							}
							slices.SortFunc(res.rows, func(a, b remoteFolder) int { return strings.Compare(a.name, b.name) })
						}
					}
					if !timer.Stop() {
						res.err = context.DeadlineExceeded
					}
					if res.err == nil {
						break
					}
					closeStore()
					if !reused || r.ctx.Err() != nil {
						break
					}
					res.err = nil
					reused = false
				}
			}
			select {
			case r.replies <- res:
			case <-r.ctx.Done():
				return
			}
		}
	}
}

type remoteNavigation struct {
	endpoint                  syncEndpoint
	places                    remotePlaces
	current, selected, filter string
	cache                     map[string]remoteListing
	expanded                  map[string]bool
	history                   []string
	index                     int
	byDate, descending        bool
	visible                   []remoteFolder
}

func newRemoteNavigation(e syncEndpoint) remoteNavigation {
	n := remoteNavigation{endpoint: e, cache: map[string]remoteListing{}, expanded: map[string]bool{}, index: -1}
	var all map[string]remotePlaces
	if readJSON(remotePlacesFile, &all) == nil {
		n.places = all[e.placeKey()]
	}
	return n
}
func (n *remoteNavigation) target() string {
	if n.selected != "" {
		return path.Join(n.current, n.selected)
	}
	return n.current
}
func (n *remoteNavigation) cached(q remoteQuery) (remoteListing, bool) {
	v, ok := n.cache[q.dir]
	return v, ok && q.action != folderConfirm && time.Since(v.at) < 2*time.Minute
}
func (n *remoteNavigation) apply(res remoteReply) {
	if res.err != nil {
		return
	}
	n.cache[res.dir] = res.remoteListing
	if len(n.cache) > 64 {
		oldest := ""
		for k, v := range n.cache {
			if k != n.current && k != res.dir && (oldest == "" || v.at.Before(n.cache[oldest].at)) {
				oldest = k
			}
		}
		delete(n.cache, oldest)
	}
	if res.action == folderExpand {
		n.expanded[res.dir] = true
		return
	}
	if res.action == folderHistory {
		n.index = res.index
	} else if n.current != res.dir {
		n.history = append(n.history[:n.index+1], res.dir)
		n.index = len(n.history) - 1
	}
	for p := res.dir; p != "/"; p = path.Dir(p) {
		n.expanded[path.Dir(p)] = true
	}
	n.current, n.selected, n.filter = res.dir, "", ""
	n.updateRows()
}
func (n *remoteNavigation) updateRows() {
	n.visible = n.visible[:0]
	q := strings.ToLower(n.filter)
	for _, row := range n.cache[n.current].rows {
		if q == "" || strings.Contains(strings.ToLower(row.name), q) {
			n.visible = append(n.visible, row)
		}
	}
	slices.SortFunc(n.visible, func(a, b remoteFolder) int {
		order := 0
		if n.byDate {
			order = a.modified.Compare(b.modified)
		}
		if order == 0 {
			order = cmp.Compare(a.name, b.name)
		}
		if n.descending {
			return -order
		}
		return order
	})
}

// Include ancestors of an absolute starting path even when the account is
// allowed to list the chosen directory but not its parents.
func (n *remoteNavigation) branches(dir string) []string {
	var children []string
	for _, v := range n.cache[dir].rows {
		children = append(children, path.Join(dir, v.name))
	}
	prefix := strings.TrimSuffix(dir, "/") + "/"
	if n.current != dir && strings.HasPrefix(n.current, prefix) {
		name, _, _ := strings.Cut(strings.TrimPrefix(n.current, prefix), "/")
		next := prefix + name
		if !slices.Contains(children, next) {
			children = append(children, next)
		}
	}
	return children
}
