package desktop

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Options and causal history are local to a sharing group and never enter the
// portable archive. Only the intersecting, per-content cells cross the network.
const (
	pRating20 = iota
	pFavorite20
	pTags20
	pAlbum20
	pAI20
	pStudy20
	pFeedback20
	pRule20
	pPeople20
	pLook20
	pKinds20
	pAll20 = 1<<pKinds20 - 1
	pMax20 = 10 << 20
)

var pNames20 = [pKinds20]string{"我的评分", "收藏", "手动标签", "自定义相册", "AI 评分", "摄影笔记", "审美反馈", "评分筛选规则", "人物人工标注", "界面外观"}

type pVector20 map[string]uint64
type pCell20 struct {
	V string
	C pVector20
}
type pWire20 struct {
	Schema int
	Mask   uint64
	Rows   map[string]pCell20
}
type pChange20 struct {
	Key, Peer, Before string
	At                int64
	Cell              pCell20
}
type pBook20 struct {
	Mask          uint64
	Node, Profile string
	Cells         map[string]pCell20
	Conflicts     map[string]pChange20
	History       []pChange20
	name, notice  string
	dirty         bool
	files         map[string]string
}

var personalBook20 *pBook20

func pProfile20() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(taste5Name()+"\x00"+tasteCurrent().ProfileKey)))
}

func pNode20() (string, error) {
	var id [8]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(id[:]), nil
}

// Decisions can also exist in the encrypted conflict queue. Erasing a local
// person's index or resetting the application must include those copies.
func pDiscard20(base string, remove uint64) error {
	if base == "" || !privacyLocalPath(base) {
		return errLocalOnly
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "lan-personal-") || !strings.HasSuffix(name, ".dat") || !validHash110(strings.TrimSuffix(strings.TrimPrefix(name, "lan-personal-"), ".dat")) {
			continue
		}
		path := filepath.Join(base, name)
		if !entry.Type().IsRegular() || !privacyLocalPath(path) {
			return errLocalOnly
		}
		if remove == pAll20 {
			if e := removePrivateFile(path); e != nil {
				return e
			}
			continue
		}
		if !localProtection.Load() {
			return errPrivateData
		}
		data, e := os.ReadFile(path)
		if e != nil || !bytes.HasPrefix(data, []byte(privateHeader)) {
			return errPrivateData
		}
		raw, e := unprotectLocal(data[len(privateHeader):])
		b := &pBook20{name: path}
		if e != nil || json.Unmarshal(raw, b) != nil {
			return errPrivateData
		}
		if b.Mask&remove == 0 {
			continue
		}
		if e = b.restrict(b.Mask&^remove, b.Profile); e != nil {
			return e
		}
	}
	return nil
}

func pLocal20(group string) *pBook20 {
	if group == "" || appBase == "" || !localProtection.Load() || privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	name := fmt.Sprintf("lan-personal-%x.dat", sha256.Sum256([]byte(group)))
	path := dataPath(name)
	if b := personalBook20; b != nil && b.name == path {
		return b
	}
	b := &pBook20{name: path}
	if loadCloudPrivate20(name, b) != nil || b.Mask&^pAll20 != 0 {
		return nil
	}
	if b.Node == "" {
		id, e := pNode20()
		if e != nil {
			return nil
		}
		b.Node = id
	}
	if b.Cells == nil {
		b.Cells = make(map[string]pCell20)
	}
	if b.Conflicts == nil {
		b.Conflicts = make(map[string]pChange20)
	}
	personalBook20 = b
	return b
}
func (b *pBook20) save() error {
	if !b.dirty {
		return nil
	}
	raw, err := json.Marshal(b)
	if err == nil {
		err = writePrivateBytes(b.name, raw, false)
	}
	if err == nil {
		b.dirty = false
	} else {
		b.notice = "同步记录写入失败，请检查磁盘空间。"
	}
	return err
}
func personalMask20(group string) uint64 {
	b := pLocal20(group)
	if b == nil {
		return 0
	}
	m := b.Mask
	if !peopleAccess95() {
		m &^= 1 << pPeople20
	}
	if b.Profile != pProfile20() {
		m &^= 1<<pRating20 | 1<<pFeedback20
	}
	return m
}
func personalEnabled20(group string) bool       { return personalMask20(group) != 0 }
func pKey20(kind int, id, suffix string) string { return string(rune('0'+kind)) + id + suffix }
func pKind20(k string) int {
	if len(k) < 65 || k[0] < '0' || k[0] >= '0'+pKinds20 {
		return -1
	}
	return int(k[0] - '0')
}
func pAllowed20(m uint64, k string) bool { i := pKind20(k); return i >= 0 && m&(1<<i) != 0 }
func pValue20(v any) string              { raw, _ := json.Marshal(v); return string(raw) }
func pParse20(s string, v any) bool {
	return json.Unmarshal([]byte(s), v) == nil && s == pValue20(v)
}
func pClean20(s string, limit int) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > limit || strings.ContainsAny(s, "\x00\\") {
		return false
	}
	for i := 0; i+2 < len(s); i++ {
		if s[i+1] == ':' && s[i+2] == '/' {
			return false
		}
	}
	return !strings.HasPrefix(s, "/") && !strings.Contains(s, " //")
}

type pPerson20 struct {
	Name string
	Ref  int8
}
type pVote20 struct {
	Level    int
	Portrait bool
	Aspect   int
}
type pMarks20 [6]int

// Only propagate portable styling. Window geometry, onboarding, language,
// screen layout and OS access preferences stay with the local device.
type pLookSettings20 struct {
	Theme, Preset, FixedColor  int
	NoTint, NoGlow, NoBackdrop bool
}

func lookSettings20(a appearanceSettings) pLookSettings20 {
	return pLookSettings20{a.Theme, a.Preset, a.FixedColor, a.NoTint, a.NoGlow, a.NoBackdrop}
}
func (s pLookSettings20) valid() bool {
	return s.Theme >= 0 && s.Theme <= 3 && s.FixedColor >= 0 && s.FixedColor < len(flowColors) && s.Preset >= 0 && s.Preset <= len(visualPresets) && (s.Preset == 0 || visualPresets[s.Preset-1].mode == s.Theme)
}

var pLookKey20 = pKey20(pLook20, strings.Repeat("0", 64), "")
var pRuleKey20 = pKey20(pRule20, strings.Repeat("0", 64), "")
var pWeightKey20 = pKey20(pFeedback20, strings.Repeat("0", 64), "weights")

// A comparison and the same comparison shown in the opposite order are one decision.
func pPair20(a tasteAnswer, kind byte) (string, string) {
	if a.Left > a.Right {
		a.Left, a.Right = a.Right, a.Left
		if a.Choice == tasteLeft {
			a.Choice = tasteRight
		} else if a.Choice == tasteRight {
			a.Choice = tasteLeft
		}
	}
	return pKey20(pFeedback20, a.Left, string([]byte{kind, '0' + byte(a.Focus)})+a.Right), strconv.Itoa(a.Choice)
}

func pValid20(k, v string) bool {
	kind := pKind20(k)
	if kind < 0 || !validHash110(k[1:65]) || len(v) > 48000 {
		return false
	}
	extra := k[65:]
	switch kind {
	case pLook20:
		var look pLookSettings20
		return k == pLookKey20 && (v == "" || pParse20(v, &look) && look.valid())
	case pAlbum20:
		if strings.TrimSpace(extra) == "" || strings.TrimSpace(extra) != extra || !pClean20(extra, 64) || strings.ContainsAny(extra, "/\r\n") {
			return false
		}
	case pPeople20:
		if !validHash110(extra) {
			return false
		}
	case pFeedback20:
		if k == pWeightKey20 {
			var weights [5]int
			return v == "" || pParse20(v, &weights) && taste6WeightsValid(weights)
		}
		if extra != "" {
			return len(extra) == 66 && strings.IndexByte("apd", extra[0]) >= 0 && extra[1] >= '0' && extra[1] < '0'+focusCount && validHash110(extra[2:]) && extra[2:] > k[1:65] && (v == "" || len(v) == 1 && v[0] >= '1' && v[0] <= '5')
		}
	default:
		if extra != "" || kind == pRule20 && k != pRuleKey20 {
			return false
		}
	}
	if v == "" {
		return true
	}
	switch kind {
	case pRating20:
		n, e := strconv.Atoi(v)
		return e == nil && n >= 0 && n <= 100 && v == strconv.Itoa(n)
	case pAlbum20, pFavorite20:
		return v == "1"
	case pTags20:
		var tags []string
		if !pParse20(v, &tags) || len(tags) == 0 || len(tags) > 32 {
			return false
		}
		for _, t := range tags {
			if strings.TrimSpace(t) == "" || !pClean20(t, 64) || strings.ContainsAny(t, "\r\n") {
				return false
			}
		}
		return true
	case pAI20:
		var a pMarks20
		return pParse20(v, &a) && slices.Min(a[:]) >= 0 && slices.Max(a[:]) <= 100
	case pStudy20:
		var s studyEntry
		if !pParse20(v, &s) || s.Path != "" || !pClean20(s.Text, 6000) || s.Lesson < 0 || s.Lesson >= len(studyTasks) {
			return false
		}
		for _, d := range append(s.Completed[:], s.Finished) {
			if d != "" {
				if _, e := time.Parse(time.DateOnly, d); e != nil {
					return false
				}
			}
		}
		return true
	case pRule20:
		var g scoreGate
		return pParse20(v, &g) && (preferences{ScoreGate: g}).validate() == nil
	case pFeedback20:
		var a pVote20
		return pParse20(v, &a) && a.Level >= -2 && a.Level <= 2 && (a.Aspect == 0 || a.Aspect == feedbackPerson || a.Aspect == feedbackComposition)
	case pPeople20:
		var m pPerson20
		return pParse20(v, &m) && pClean20(m.Name, 64) && cleanPerson(m.Name) == m.Name && m.Ref >= -1 && m.Ref <= 1
	}
	return false
}
func pDecode20(raw []byte) (pWire20, bool) {
	var w pWire20
	if len(raw) == 0 || len(raw) > pMax20 || json.Unmarshal(raw, &w) != nil || w.Schema != 1 || w.Mask == 0 || w.Mask&^pAll20 != 0 || len(w.Rows) > 90000 {
		return w, false
	}
	for k, c := range w.Rows {
		if !pAllowed20(w.Mask, k) || !pValid20(k, c.V) || len(c.C) == 0 || len(c.C) > 64 {
			return w, false
		}
		for node, n := range c.C {
			if len(node) != 16 || n == 0 || n >= 1<<60 {
				return w, false
			}
			if _, e := hex.DecodeString(node); e != nil {
				return w, false
			}
		}
	}
	return w, true
}
func personalFilter20(raw []byte, mask uint64) []byte {
	if mask == 0 {
		return nil
	}
	w, ok := pDecode20(raw)
	if !ok {
		return nil
	}
	w.Mask &= mask
	maps.DeleteFunc(w.Rows, func(k string, _ pCell20) bool { return !pAllowed20(w.Mask, k) })
	if len(w.Rows) == 0 {
		return nil
	}
	data, _ := json.Marshal(w)
	if len(data) > pMax20 {
		return nil
	}
	return data
}
func (v pVector20) covers(other pVector20) bool {
	for n, x := range other {
		if v[n] < x {
			return false
		}
	}
	return true
}
func (v pVector20) join(other pVector20) pVector20 {
	c := make(pVector20, len(v)+1)
	maps.Copy(c, v)
	for n, x := range other {
		c[n] = max(c[n], x)
	}
	return c
}
func (b *pBook20) set(k, v string, other pVector20) {
	c := b.Cells[k].C.join(other)
	c[b.Node]++
	b.Cells[k] = pCell20{v, c}
	b.dirty = true
}
func (b *pBook20) reconcile(s *pSnapshot20) {
	for k, old := range b.Cells {
		if !s.accept(k) {
			continue
		}
		if _, ok := s.values[k]; !ok && old.V != "" {
			// A local AI cache reset or feedback eviction isn't a remote deletion.
			if pKind20(k) == pAI20 || pKind20(k) == pFeedback20 && k != pWeightKey20 {
				continue
			}
			b.set(k, "", nil)
		}
	}
	for k, v := range s.values {
		if b.Cells[k].V != v && s.accept(k) {
			b.set(k, v, nil)
		}
	}
	for id, r := range b.Conflicts {
		if b.Cells[r.Key].C.covers(r.Cell.C) {
			delete(b.Conflicts, id)
			b.dirty = true
		} else if r.Before != b.Cells[r.Key].V {
			r.Before = b.Cells[r.Key].V
			b.Conflicts[id] = r
			b.dirty = true
		}
	}
}
func (b *pBook20) encode(s *pSnapshot20) []byte {
	w := pWire20{1, s.mask, map[string]pCell20{}}
	for k, c := range b.Cells {
		if s.accept(k) && s.values[k] == c.V {
			w.Rows[k] = c
		}
	}
	if len(w.Rows) == 0 {
		return nil
	}
	data, e := json.Marshal(w)
	if e != nil || len(data) > pMax20 || len(w.Rows) > 90000 {
		b.notice = "资料超过 10 MiB 或 9 万项，请减少同步类别。"
		return nil
	}
	return data
}
func personalExport20(group string, files map[string]string) []byte {
	mask := personalMask20(group)
	if mask == 0 {
		return nil
	}
	b := pLocal20(group)
	b.files = files
	s := pRead20(mask, files)
	b.reconcile(s)
	if b.save() != nil {
		return nil
	}
	return b.encode(s)
}

// A merge is automatic only when causally newer. Equal edits on two machines
// coalesce. Divergent offline decisions stay local until a person resolves them.
func (b *pBook20) merge(peer string, w pWire20, s *pSnapshot20) map[string]pCell20 {
	changes := make(map[string]pCell20)
	for k, c := range w.Rows {
		if !s.accept(k) {
			continue
		}
		old := b.Cells[k]
		if old.C.covers(c.C) {
			continue
		}
		if len(old.C.join(c.C)) > 63 {
			continue
		}
		if old.V == c.V {
			b.Cells[k] = pCell20{old.V, old.C.join(c.C)}
			b.dirty = true
		} else if pKind20(k) == pAI20 && s.nativeAI[k[1:65]] {
			// Independent local analysis is preferred. Never erase local model data.
			continue
		} else if !c.C.covers(old.C) {
			id := peer + "|" + k
			was, ok := b.Conflicts[id]
			if !ok || !was.Cell.C.covers(c.C) {
				if !ok && len(b.Conflicts) >= 1000 {
					b.notice = "待确认项目已满，请先处理冲突。"
					continue
				}
				b.Conflicts[id] = pChange20{k, peer, old.V, time.Now().Unix(), c}
				b.dirty = true
			}
		} else {
			changes[k] = c
		}
	}
	return changes
}
func (b *pBook20) commit(k, peer string, c pCell20) {
	prev := b.Cells[k]
	b.Cells[k] = c
	b.dirty = true
	delete(b.Conflicts, peer+"|"+k)
	if prev.V == c.V {
		return
	}
	b.History = append(b.History, pChange20{k, peer, prev.V, time.Now().Unix(), c})
	if len(b.History) > 200 {
		b.History = b.History[len(b.History)-200:]
	}
}
func personalImport20(group, peerID string, files map[string]string, raw []byte) string {
	mask := personalMask20(group)
	if mask == 0 || peerID == "" || len(peerID) > 128 || len(raw) == 0 {
		return ""
	}
	w, ok := pDecode20(raw)
	if !ok {
		return "个人资料格式异常，已跳过"
	}
	if mask&w.Mask == 0 {
		return ""
	}
	b := pLocal20(group)
	b.files = files
	s := pRead20(mask&w.Mask, files)
	b.reconcile(s)
	changes := b.merge(peerID, w, s)
	applied := s.apply(changes)
	for _, k := range applied {
		b.commit(k, peerID, changes[k])
	}
	msg := fmt.Sprintf("已应用 %d 项 · 待确认 %d 项", len(applied), len(b.Conflicts))
	if len(applied) < len(changes) {
		msg += " · 部分资料待重试"
	}
	b.notice = msg
	if b.save() != nil {
		return b.notice
	}
	return msg
}
