package desktop

import "path/filepath"

type stripItem18 struct {
	idx     int
	path    string
	pending <-chan *studyImage
	im      *studyImage
}

func (v *studyInspection) tile18(i int) rect {
	w := min(int32(132), (v.width-342)/5)
	x := (v.width-302-5*w)/2 + int32(i)*w
	return rect{x, v.height - 91, x + w - 6, v.height - 12}
}
func (u *studyUI) pollStrip18() bool {
	if len(u.list) < 2 {
		return false
	}
	idx := selected(u.controls[psPick])
	start := max(0, min(idx-2, len(u.list)-5))
	changed := false
	for i := 0; i < 5 && i+start < len(u.list); i++ {
		s := &u.inspect.strip[i]
		path := u.list[i+start]
		if !studyAllowed(path) || viewerPending(path) {
			if s.path != "" {
				*s = stripItem18{}
				changed = true
			}
			continue
		}
		if s.path != path {
			*s = stripItem18{idx: i + start, path: path}
		}
		if s.im != nil {
			continue
		}
		if s.pending == nil {
			s.pending = studyPreviewSized(path, renderSize{124, 72})
		}
		select {
		case s.im = <-s.pending:
			changed = true
		default:
		}
	}
	return changed
}
func (u *studyUI) paintStrip18(dc uintptr) {
	v := u.inspect
	if len(u.list) < 2 || v.height < 440 {
		return
	}
	for i, s := range v.strip {
		if s.path == "" || !studyAllowed(s.path) || viewerPending(s.path) {
			continue
		}
		r := v.tile18(i)
		col := uintptr(studyLine)
		if s.path == u.shot.path {
			col = studyMint
		}
		box(dc, r, studyWell, col, 6)
		if s.im != nil && len(s.im.px) > 0 {
			drawViewerFit(dc, rect{r.Left + 3, r.Top + 3, r.Right - 3, r.Bottom - 3}, s.im.size, s.im.px)
		} else {
			label(dc, r, filepath.Base(s.path), smallFont, studyDim, 1)
		}
	}
}
func (u *studyUI) clickStrip18(p point) bool {
	if len(u.list) < 2 || u.inspect.height < 440 {
		return false
	}
	for i, s := range u.inspect.strip {
		if u.inspect.tile18(i).contains(p) && s.idx < len(u.list) && u.list[s.idx] == s.path && studyAllowed(s.path) && !viewerPending(s.path) {
			setSelection(u.controls[psPick], s.idx)
			u.perform(psPick)
			return true
		}
	}
	return false
}
