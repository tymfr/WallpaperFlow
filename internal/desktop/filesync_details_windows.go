package desktop

import (
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Each displayed row refers to the original preview. Sorting or filtering this
// projection must never reorder jobs or change the scope of a sync.
const (
	detailAll = iota
	detailRight
	detailLeft
	detailConflict
	detailArchive
	detailSkipped
	detailBoth
	detailFilters
)

type syncDetailFile struct {
	index          int
	folder, search string
}

type syncDetailRow struct {
	index  int // -1 is a directory heading
	folder string
	count  int
}

type syncDetails struct {
	files            []syncDetailFile
	rows             []syncDetailRow
	folded           map[string]bool
	selected, filter int
	query            string
	counts           [detailFilters]int
	bytes            int64
	same             int
	twoWay, choosing bool
	top              int
	hint             string
}

func syncDetailMode(c syncChange) int {
	switch c.Action {
	case "冲突":
		return detailConflict
	case "删除":
		return detailArchive
	case "跳过":
		return detailSkipped
	case "保留双方":
		return detailBoth
	}
	if c.Reverse {
		return detailLeft
	}
	return detailRight
}

func (t syncTask) sideLabel(i int) string {
	label := t.Ends[i].Protocol
	if label == "" {
		label = "本机"
	}
	if t.Ends[0].Protocol == t.Ends[1].Protocol {
		return label + []string{" A", " B"}[i]
	}
	return label
}

// Local-only previews store absolute paths. Mixed and remote previews store
// slash-separated paths relative to the respective endpoint, even locally.
func (t syncTask) detailPath(side int, rel string) string {
	root := [2]string{t.A, t.B}[side]
	ep := t.Ends[side]
	if ep.Protocol != "" {
		return strings.ToLower(ep.Protocol) + "://" + ep.address() + path.Join(root, rel)
	}
	if rel == "" {
		return root
	}
	if !t.remote() {
		return rel
	}
	return filepath.Join(root, filepath.FromSlash(rel))
}

type syncDetailInfo struct {
	roles, paths [2]string
	note         string
}

func (t syncTask) inspectChange(c syncChange) syncDetailInfo {
	s := syncDetailInfo{roles: [2]string{t.sideLabel(0), t.sideLabel(1)}, paths: [2]string{t.detailPath(0, c.Left.Path), t.detailPath(1, c.Right.Path)}}
	switch syncDetailMode(c) {
	case detailConflict, detailSkipped:
		s.note = "冲突待处理，本轮不会自动执行"
		if c.Action == "跳过" {
			s.note = "本轮不更改两端文件"
		}
		if !c.Left.exists() {
			s.paths[0] = ""
		}
		if !c.Right.exists() {
			s.paths[1] = ""
		}
	case detailArchive:
		side := 1
		if c.Reverse {
			side = 0
		}
		current := s.paths[side]
		archive := filepath.Join(filepath.Dir(current), syncArchive)
		if t.Ends[side].Protocol != "" {
			_, dst := c.pair()
			archive = t.detailPath(side, path.Join(path.Dir(dst.Path), syncArchive))
		}
		s.roles = [2]string{"移走文件", "历史目录"}
		s.paths = [2]string{current, archive}
		s.note = t.sideLabel(side) + " 的文件将移入历史目录，执行时创建独立子目录"
	case detailBoth:
		s.note = "保留双方，执行时在两侧原目录分配可用的版本号"
		if !t.Both {
			s.note = "保留双方，仅在目标目录分配可用的版本号"
		}
	default:
		if c.Reverse {
			s.paths[0], s.paths[1] = s.paths[1], s.paths[0]
		}
		s.roles = [2]string{"来源文件", "目标文件"}
		s.note = "复制到目标目录"
		if c.Action == "更新" {
			s.note = "先将目标旧版本移入历史目录，再写入新版本"
		}
	}
	return s
}

func newSyncDetails(t syncTask, p *syncPreview) *syncDetails {
	d := &syncDetails{selected: -1, twoWay: t.Both, folded: map[string]bool{}, same: syncIdenticalCount(p.Same), files: make([]syncDetailFile, 0, len(p.Rows))}
	for i, c := range p.Rows {
		rel := filepath.ToSlash(syncRelative(t, c))
		folder := path.Dir(rel)
		search := rel
		if path.Base(rel) != filepath.Base(c.Right.Path) {
			search += "\n" + filepath.Base(c.Right.Path)
		}
		d.files = append(d.files, syncDetailFile{i, folder, strings.ToLower(search)})
	}
	sort.SliceStable(d.files, func(i, j int) bool {
		a, b := d.files[i], d.files[j]
		if a.folder != b.folder {
			return a.folder < b.folder
		}
		return a.search < b.search
	})
	return d
}

func (d *syncDetails) rebuild(p *syncPreview) int {
	d.rows = d.rows[:0]
	d.bytes = 0
	d.counts = [detailFilters]int{}
	d.counts[detailAll] = len(p.Rows)
	group, first, selected := -1, -1, -1
	for _, f := range d.files {
		c := p.Rows[f.index]
		mode := syncDetailMode(c)
		d.counts[mode]++
		switch mode {
		case detailRight:
			d.bytes += c.Left.Size
		case detailLeft:
			d.bytes += c.Right.Size
		case detailBoth:
			d.bytes += c.Left.Size
			if d.twoWay {
				d.bytes += c.Right.Size
			}
		}
		if d.filter != detailAll && d.filter != mode || !strings.Contains(f.search, d.query) {
			continue
		}
		if group < 0 || d.rows[group].folder != f.folder {
			group = len(d.rows)
			d.rows = append(d.rows, syncDetailRow{index: -1, folder: f.folder})
		}
		d.rows[group].count++
		if d.folded[f.folder] {
			continue
		}
		if first < 0 {
			first = len(d.rows)
		}
		if d.selected == f.index {
			selected = len(d.rows)
		}
		d.rows = append(d.rows, syncDetailRow{index: f.index})
	}
	if selected < 0 {
		selected = first
	}
	d.selected = -1
	if selected >= 0 {
		d.selected = d.rows[selected].index
	}
	return selected
}

func (d *syncDetails) executable() int {
	return d.counts[detailAll] - d.counts[detailConflict] - d.counts[detailSkipped]
}
func (d *syncDetails) confirm() string {
	return fmt.Sprintf("执行全部 %d 项变更？其中 %d 项移入历史目录，预计传输 %s。\n筛选仅影响显示。本轮不执行冲突 %d 项、跳过 %d 项。", d.executable(), d.counts[detailArchive], assetSize(d.bytes), d.counts[detailConflict], d.counts[detailSkipped])
}
