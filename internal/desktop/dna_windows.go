package desktop

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"strings"
	"sync"
)

type dnaConfig struct {
	Enabled bool
	Weights [8]int
}
type contourCache struct {
	Revision   int                  `json:",omitempty"`
	Pending    map[string]bool      `json:",omitempty"`
	Advanced   bool                 `json:",omitempty"`
	Details    map[string]meshShape `json:",omitempty"`
	Shapes     map[string]contourShape
	References map[string]bool
}
type contourProfile struct {
	n      float64
	center [4]float64
}

func (p *contourProfile) add(shape contourShape, weight float64) {
	if shape == (contourShape{}) || weight <= 0 {
		return
	}
	p.n += weight
	for i, x := range shape {
		p.center[i] += (float64(x) - p.center[i]) * weight / p.n
	}
}
func (p contourProfile) similarity(shape contourShape) float64 {
	if p.n == 0 || shape == (contourShape{}) {
		return 0
	}
	var d float64
	for i, x := range shape {
		d += math.Pow((float64(x)-p.center[i])/3, 2)
	}
	return math.Exp(-d / 5)
}

var dna struct {
	sync.RWMutex
	cfg        dnaConfig
	cache      contourCache
	yes, no    contourProfile
	profile    meshProfile
	usable     int
	training   map[string]bool
	generation uint64
	dirty      int
	warning    bool
}

func dnaLearnLocked() {
	dna.yes = contourProfile{}
	dna.no = contourProfile{}
	dna.profile = meshProfile{}
	dna.training = nil
	if !dna.cfg.Enabled {
		return
	}
	for d := range dna.cache.References {
		if !feedbackInvalidSample(d) {
			dna.yes.add(dna.cache.Shapes[d], 1)
		}
	}
	// User choices carry more weight than an unlabelled reference.
	f := taste5MeshFile(tasteCurrent())
	dna.profile.train(dna.cache, f)
	dna.training = map[string]bool{}
	vote := func(d string, n int) {
		if feedbackInvalidSample(d) {
			return
		}
		if n != 0 {
			dna.training[d] = true
		}
		if n > 0 {
			dna.yes.add(dna.cache.Shapes[d], float64(n)*4)
		} else if n < 0 {
			dna.no.add(dna.cache.Shapes[d], float64(-n)*4)
		}
	}
	for _, a := range [][]tasteAnswer{f.Answers, f.Portraits, f.Daily} {
		for _, pair := range a {
			if detailFocus(pair.Focus) && pair.Choice != tasteSkip {
				dna.training[pair.Left] = true
				if pair.Right != "" {
					dna.training[pair.Right] = true
				}
			}
			if pair.Focus != focusOverall {
				continue
			}
			l, r := tasteLevels(pair.Choice)
			vote(pair.Left, l)
			vote(pair.Right, r)
		}
	}
	for _, v := range f.Feedback {
		vote(v.Digest, v.Level)
	}
	for _, v := range f.Ratings {
		vote(v.Digest, taste4Vote(v))
	}
}
func dnaLearn() { dna.Lock(); defer dna.Unlock(); dnaLearnLocked() }
func dnaStart() {
	dna.Lock()
	defer dna.Unlock()
	dna.generation++
	dna.dirty = 0
	dna.usable = 0
	dna.warning = false
	dna.cfg = dnaConfig{}
	dna.cache = contourCache{}
	if readJSON("dna.json", &dna.cfg) != nil {
		dna.cfg = dnaConfig{}
		dna.warning = true
	}
	for i, w := range dna.cfg.Weights {
		dna.cfg.Weights[i] = max(-3, min(3, w))
	}
	if dna.cfg.Enabled {
		if !localProtection.Load() || readJSON("contour.json", &dna.cache) != nil {
			dna.cfg.Enabled = false
			dna.warning = true
			dna.cache = contourCache{}
		}
	}
	if dna.cache.Advanced && dna.cache.Revision < 3 {
		dna.cache.Advanced = false
	}
	for _, v := range dna.cache.Details {
		if v != (meshShape{}) {
			dna.usable++
		}
	}
	dnaLearnLocked()
}
func dnaSaveLocked() error {
	if dna.dirty == 0 || !dna.cfg.Enabled {
		return nil
	}
	if !localProtection.Load() {
		return errors.New("请启用本机加密")
	}
	b, err := json.Marshal(dna.cache)
	if err == nil {
		err = writePrivateBytes(dataPath("contour.json"), b, false)
	}
	dna.warning = err != nil
	if err == nil {
		dna.dirty = 0
	}
	return err
}
func dnaFlush() { dna.Lock(); defer dna.Unlock(); _ = dnaSaveLocked() }
func dnaStop() {
	dna.Lock()
	defer dna.Unlock()
	_ = dnaSaveLocked()
	dna.generation++
	dna.cfg = dnaConfig{}
	dna.cache = contourCache{}
	dna.usable = 0
	dna.dirty = 0
	dnaLearnLocked()
}
func dnaConfigure(c dnaConfig, erase bool) error {
	if f := tasteCurrent(); f.ProfileKey != "" && !erase {
		if c.Enabled && !localProtection.Load() {
			return errors.New("轮廓学习需要本机加密")
		}
		if f.Weights != c.Weights {
			f.Weights = c.Weights
			if e := tasteStore(f); e != nil {
				return e
			}
		}
		dna.RLock()
		c.Weights = dna.cfg.Weights
		dna.RUnlock()
	}
	dna.Lock()
	defer dna.Unlock()
	if c.Enabled && !localProtection.Load() {
		return errors.New("轮廓学习需要本机加密")
	}
	if erase {
		c.Enabled = false
	}
	if err := atomicJSON(dataPath("dna.json"), c); err != nil {
		return err
	}
	if dna.cfg.Enabled && !c.Enabled && !erase {
		if dna.cache.Advanced {
			dna.cache.Advanced = false
			dna.dirty++
		}
		if err := dnaSaveLocked(); err != nil {
			dna.warning = true
		}
	}
	dna.cfg = c
	dna.generation++
	if !c.Enabled {
		dna.cache = contourCache{}
		dna.usable = 0
		dna.dirty = 0
	}
	if erase {
		if err := os.Remove(dataPath("contour.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
			dnaLearnLocked()
			return err
		}
		dna.warning = false
	} else if c.Enabled && dna.cache.Shapes == nil && dna.cache.Details == nil {
		if err := readJSON("contour.json", &dna.cache); err != nil {
			dna.cache = contourCache{}
			dna.cfg.Enabled = false
			dna.warning = true
			dnaLearnLocked()
			return err
		}
	}
	if c.Enabled {
		if dna.cache.Revision < 3 {
			dna.cache.Advanced = false
		}
		dna.usable = 0
		for _, v := range dna.cache.Details {
			if v != (meshShape{}) {
				dna.usable++
			}
		}
	}
	dnaLearnLocked()
	return nil
}
func dnaOptions() dnaConfig { dna.RLock(); defer dna.RUnlock(); return taste5DNA(dna.cfg) }
func clearContours() error {
	dna.RLock()
	cfg := dna.cfg
	dna.RUnlock()
	return dnaConfigure(cfg, true)
}
func dnaReset() error { return dnaConfigure(dnaConfig{}, true) }
func contourMissing(d string) bool {
	dna.RLock()
	defer dna.RUnlock()
	_, found := dna.cache.Shapes[d]
	if dna.cache.Advanced {
		_, found = dna.cache.Details[d]
		if dna.cache.Pending[d] {
			found = false
		}
	}
	return dna.cfg.Enabled && d != "" && !found
}
func dnaAnalyze(d string, img renderBitmap, faces []subjectBox) {
	if !contourMissing(d) || sensitivePending(d) || aiPrivate.Load() {
		return
	}
	dna.RLock()
	gen := dna.generation
	advanced := dna.cache.Advanced
	dna.RUnlock()
	var shape contourShape
	var detail meshShape
	var err error
	if advanced {
		detail, err = meshPredict(img, faces)
	} else {
		shape, err = contourPredict(img, faces)
	}
	dna.Lock()
	defer dna.Unlock()
	if !dna.cfg.Enabled || gen != dna.generation || aiPrivate.Load() || sensitivePending(d) {
		return
	}
	if err != nil {
		dna.warning = true
		return
	}
	if advanced {
		if dna.cache.Details == nil {
			dna.cache.Details = map[string]meshShape{}
		}
		if _, ok := dna.cache.Details[d]; ok && !dna.cache.Pending[d] {
			return
		}
		if dna.cache.Details[d] != (meshShape{}) {
			dna.usable--
		}
		delete(dna.cache.Pending, d)
		dna.cache.Details[d] = detail
		if detail != (meshShape{}) {
			dna.usable++
		}
	} else {
		if dna.cache.Shapes == nil {
			dna.cache.Shapes = map[string]contourShape{}
		}
		dna.cache.Shapes[d] = shape
	}
	dna.dirty++
	if dna.cache.References[d] || dna.training[d] {
		dnaLearnLocked()
	}
	if dna.dirty >= 128 {
		_ = dnaSaveLocked()
	}
}
func dnaReferences(ds map[string]bool) {
	dna.Lock()
	defer dna.Unlock()
	if !dna.cfg.Enabled {
		return
	}
	oldRefs := dna.cache.References
	dna.cache.References = map[string]bool{}
	for d := range oldRefs {
		if ds != nil && feedbackHeld(d) {
			dna.cache.References[d] = true
		}
	}
	for d := range ds {
		if feedbackInvalidSample(d) {
			continue
		}
		if dna.cache.Shapes[d] != (contourShape{}) || dna.cache.Details[d] != (meshShape{}) {
			dna.cache.References[d] = true
		}
	}
	dnaLearnLocked()
	dna.dirty++
	_ = dnaSaveLocked()
}

var dnaNames = []string{"人物风格", "服装", "姿态", "构图", "环境", "色彩", "光线", "脸型轮廓"}
var dnaTerms = sync.OnceValue(func() map[string]int {
	m := map[string]int{}
	for g, tags := range aiGroups() {
		i, ok := map[string]int{"艺术风格": 0, "内容主体": 4, "时间季节": 6, "色彩风格": 5}[g]
		if ok {
			for _, tag := range tags {
				m[tag] = i
			}
		}
	}
	for i, items := range []string{"人像 人物 单人 肖像 写真 人像摄影 古风 自然妆 淡妆 精致妆 披发 马尾 盘发 长发 短发 电影感 清新 古典 温柔 冷淡 文艺", "汉服 旗袍 礼服 时装 休闲装 连衣裙 制服 西装 服饰 古装", "站姿 坐姿 半身 全身 回眸 侧脸 正面 背影 自拍", "近景人像 环境人像 居中构图 偏侧构图 左侧留白 留白", "室内 户外 街景 自然", "黑白 暖色 冷色", "逆光 柔光 自然光 夜景 黄昏 日落 清晨"} {
		for _, t := range strings.Fields(items) {
			m[t] = i
		}
	}
	return m
})

func dnaAdjustment(d string, tags []string) (int, string) {
	dna.RLock()
	defer dna.RUnlock()
	cfg := taste5DNA(dna.cfg)
	delta, why := taste4Adjustment(tags)
	recent := taste5Recent(tags)
	delta += recent
	if recent != 0 && why == "" {
		why = "近期评分纠偏"
	}
	if !cfg.Enabled && cfg.Weights == ([8]int{}) {
		return delta, why
	}
	var seen [7]bool
	for _, t := range tags {
		if i, ok := dnaTerms()[t]; ok && !seen[i] {
			seen[i] = true
			delta += cfg.Weights[i] * 2
			if cfg.Weights[i] > 0 && why == "" {
				why = t + "符合偏好"
			}
		}
	}
	detail, checked := dna.cache.Details[d]
	if cfg.Enabled && dna.cache.Advanced && checked && cfg.Weights[7] > -3 {
		n, explanation := dna.profile.adjust(detail, focusOverall)
		n = int(math.Round(float64(n) * float64(cfg.Weights[7]+3) / 3))
		if n != 0 && explanation != "" {
			why = explanation
		}
		delta += n
	} else if shape := dna.cache.Shapes[d]; cfg.Enabled && shape != (contourShape{}) && cfg.Weights[7] > -3 {
		v := 0.
		if dna.yes.n >= 4 {
			v = 12*dna.yes.similarity(shape) - 5
		}
		if dna.no.n > 0 {
			v -= 9 * dna.no.similarity(shape)
		}
		n := int(math.Round(v * float64(cfg.Weights[7]+3) / 3))
		if n >= 3 {
			why = "轮廓比例接近偏好"
		} else if n <= -3 {
			why = "轮廓匹配偏低"
		}
		delta += n
	}
	return max(-20, min(20, delta)), why
}
func dnaMatch(d string, tags []string, base int) int {
	if rating, ok := personalRating(d); ok {
		return rating.Score
	}
	delta, _ := dnaAdjustment(d, tags)
	split, blocked := feedbackAdjustment(d, tags)
	if blocked {
		return 0
	}
	return max(0, min(100, base+delta+split))
}
