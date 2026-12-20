package desktop

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"
	"photo-rotator/internal/art"
	"slices"
	"strings"
	"sync"
	"time"
)

var aiTerms = art.AITerms

var aiB32 = art.AIB32

// Scores use a fixed 0..100 scale. Keep the vectors off the resident catalog.
type aiMarks struct {
	SceneIndexed                                         bool    `json:",omitempty"`
	Focal                                                float64 `json:",omitempty"`
	Styled                                               bool    `json:",omitempty"`
	People                                               uint8   `json:",omitempty"`
	Aesthetic, Technical, Fit, Composition, Color, Clean int
	HasNima, HasChinese                                  bool
	Version                                              int
}
type aiResult struct {
	People                                                                  uint8
	Score, Aesthetic, Technical, Fit, Composition, Color, Clean, Preference int
	Tags                                                                    []string
	Vector                                                                  [512]int8
	HasNima                                                                 bool
}
type aiCard struct {
	digest                                                                  string
	Original                                                                int
	Rated                                                                   bool
	Absolute, Rank, Total, Personal                                         int
	TopPercent                                                              float64
	Selection                                                               string
	Item                                                                    CatalogItem
	Score, Aesthetic, Technical, Fit, Composition, Color, Clean, Preference int
	Tags                                                                    []string
	Reason                                                                  string
	HasNima                                                                 bool
	Similarity                                                              float64
}
type aiFeature struct {
	Styled          bool  `json:",omitempty"`
	HeadChecked     bool  `json:",omitempty"`
	People          uint8 `json:",omitempty"`
	Vision, Chinese string
	Labels          []string
	Beauty, Nima    int
	HasNima         bool
}

const aiVersion = 1

func aiGrade(n int) string {
	if n >= 95 {
		return "S+"
	}
	return qualityGrade(n)
}
func aiBound(n float64) int { return int(math.Round(max(0, min(100, n)))) }

// One linear layer (512 float32 weights followed by bias) from the B/32
// LAION predictor. Only numeric data is embedded, never executable pickle.
func aiBeauty(v [512]float32) float64 {
	coefficient := func(i int) float64 {
		return float64(math.Float32frombits(binary.LittleEndian.Uint32([]byte(aiB32[4*i : 4*i+4]))))
	}
	sum := coefficient(512)
	for i, x := range v {
		sum += float64(x) * coefficient(i)
	}
	return sum
}
func aiQuantize(v []float32) []int8 {
	var peak float64
	for _, x := range v {
		peak = max(peak, math.Abs(float64(x)))
	}
	out := make([]int8, len(v))
	if peak > 0 {
		for i, x := range v {
			out[i] = int8(math.Round(127 * float64(x) / peak))
		}
	}
	return out
}
func aiPack(v []float32) string {
	x := aiQuantize(v)
	b := make([]byte, len(x))
	for i := range b {
		b[i] = byte(x[i])
	}
	return base64.RawStdEncoding.EncodeToString(b)
}
func aiUnpack(s string, v []int8) bool {
	b, e := base64.RawStdEncoding.DecodeString(s)
	if e != nil || len(b) != len(v) {
		return false
	}
	for i := range v {
		v[i] = int8(b[i])
	}
	return true
}
func aiCos(a, b []int8) float64 {
	if len(a) != len(b) {
		return 0
	}
	var x, y, z int64
	for i, t := range a {
		p, q := int64(t), int64(b[i])
		x += p * q
		y += p * p
		z += q * q
	}
	if y*z == 0 {
		return 0
	}
	return float64(x) / math.Sqrt(float64(y*z))
}
func aiSimilarity(a, b [512]int8) float64 { return aiCos(a[:], b[:]) }

var aiGroups = sync.OnceValue(func() map[string][]string {
	m := map[string][]string{}
	for _, line := range strings.Split(strings.TrimSpace(aiTerms), "\n") {
		group, rest, _ := strings.Cut(strings.TrimSpace(line), "|")
		for _, term := range strings.Split(rest, ",") {
			name, _, _ := strings.Cut(term, " ")
			m[group] = append(m[group], name)
		}
	}
	styleCategories(m)
	m["内容主体"] = append(m["内容主体"], "风景", "动物")
	m["桌面用途"] = append(m["桌面用途"], "横屏", "竖屏", "超宽屏", "多屏", "4K", "夜间桌面")
	m["图片质量"] = []string{"S+", "S", "A", "B", "C", "D"}
	m["个人偏好"] = []string{"我的最爱", "猜你喜欢", "很久没看", "潜在喜欢"}
	return m
})

func aiCategories() map[string][]string {
	out := map[string][]string{}
	for k, v := range aiGroups() {
		out[k] = slices.Clone(v)
	}
	return out
}

type aiPrompt struct {
	label, group string
	unit         [512]float32
}

var aiLabels = sync.OnceValue(func() []aiPrompt {
	out := make([]aiPrompt, 0, len(aiPrompts))
	for _, p := range aiPrompts {
		var t aiPrompt
		t.label = p.label
		for g, names := range aiGroups() {
			if slices.Contains(names, p.label) {
				t.group = g
				break
			}
		}
		raw, _ := base64.StdEncoding.DecodeString(p.vector)
		var norm float64
		for i, b := range raw {
			f := float64(int8(b))
			norm += f * f
			t.unit[i] = float32(f)
		}
		for i := range t.unit {
			t.unit[i] /= float32(math.Sqrt(norm))
		}
		out = append(out, t)
	}
	return out
})

func aiClassify(v [512]float32) []string {
	type match struct {
		name string
		sim  float32
	}
	groups := map[string][]match{}
	for i := range aiLabels() {
		p := &aiLabels()[i]
		var dot float32
		for j, x := range v {
			dot += x * p.unit[j]
		}
		groups[p.group] = append(groups[p.group], match{p.label, dot})
	}
	var out []string
	for _, g := range []string{"内容主体", "艺术风格", "情绪氛围", "时间季节", "色彩风格", "桌面用途"} {
		a := groups[g]
		slices.SortStableFunc(a, func(x, y match) int {
			if x.sim > y.sim {
				return -1
			}
			if x.sim < y.sim {
				return 1
			}
			return 0
		})
		for i, p := range a {
			if i > 0 && (g != "内容主体" || i >= 3 || p.sim < a[0].sim-.017) {
				break
			}
			if g == "内容主体" && i == 0 || p.sim >= .205 {
				if (p.name == "水印" || p.name == "文字" || p.name == "截图") && p.sim < .26 {
					continue
				}
				out = append(out, p.name)
			}
		}
	}
	for _, t := range out {
		switch t {
		case "雪山", "山川", "森林", "日落", "海洋", "海边", "湖泊", "草原", "瀑布", "雪景", "星空", "沙漠", "河流":
			if !slices.Contains(out, "风景") {
				out = append(out, "风景")
			}
		case "狗", "鸟类", "猫", "野生动物", "蝴蝶", "鱼类":
			if !slices.Contains(out, "动物") {
				out = append(out, "动物")
			}
		case "人像", "白衣":
			if !slices.Contains(out, "人物") {
				out = append(out, "人物")
			}
		}
	}
	return out
}

func aiMix(m aiMarks, p int) int {
	return (30*m.Aesthetic + 15*m.Technical + 15*m.Fit + 10*(m.Composition+m.Color+m.Clean+p) + 50) / 100
}
func aiMetrics(f aiFeature, q qualityResult) aiMarks {
	x := q.Parts
	m := aiMarks{Aesthetic: f.Beauty, Technical: x[1], Fit: (x[0] + x[2]) / 2, Composition: x[3], Color: (x[4] + x[5]) / 2, Clean: x[6], HasNima: f.HasNima, HasChinese: f.Chinese != "", Version: aiVersion}
	if f.HasNima {
		m.Technical = (2*f.Nima + x[1]) / 3
	}
	if strings.Contains(q.Notes, "水印") || slices.Contains(f.Labels, "水印") || slices.Contains(f.Labels, "文字") {
		m.Clean = max(0, m.Clean-32)
	}
	return m
}

func aiDB() (*catDatabase, error) {
	dir, e := dataDir()
	if e != nil {
		return nil, e
	}
	if e = os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	d, e := openCatDatabase(filepath.Join(dir, "ai-features.sqlite3"))
	if e != nil {
		return nil, e
	}
	if e = d.query("CREATE TABLE IF NOT EXISTS features(hash TEXT PRIMARY KEY, data TEXT NOT NULL) WITHOUT ROWID", nil); e != nil {
		d.close()
		return nil, e
	}
	return d, nil
}
func aiFeatureKey(hash string) string { return fmt.Sprintf("%d:%s", aiVersion, strings.ToLower(hash)) }
func aiRead(d *catDatabase, hash string) (aiFeature, error) {
	var f aiFeature
	e := d.query("SELECT data FROM features WHERE hash=?", func(s string) {
		if json.Unmarshal([]byte(s), &f) != nil {
			f = aiFeature{}
		}
	}, aiFeatureKey(hash))
	return f, e
}
func aiPickVector(digest string) (v [512]int8, ok bool) {
	d, e := aiDB()
	if e != nil {
		return v, false
	}
	defer d.close()
	f, e := aiRead(d, digest)
	ok = e == nil && aiUnpack(f.Vision, v[:])
	return v, ok
}

type aiAnalyzer struct {
	lastInference                  time.Time
	people, checkHead, skipContour bool
	ctx                            context.Context
	db                             *catDatabase
	model                          string
	clip                           *clipSession
	nima                           *nimaSession
	cn                             *chineseImageSession
	needNima, held, verified       bool
}

var aiSlot = make(chan struct{}, 1)

func newAIAnalyzer(ctx context.Context) (*aiAnalyzer, error) {
	d, e := aiDB()
	if e != nil {
		return nil, e
	}
	return &aiAnalyzer{db: d, ctx: ctx, model: clipPath(), needNima: visionMode() != 1 && aiModelReady("nima")}, nil
}

// A decoded 8K surface can exceed the memory of both neural networks.
// Release their native allocations before GDI+ expands a large frame.
func (a *aiAnalyzer) beforeDecode(path string) {
	if a == nil || a.clip == nil && a.nima == nil {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	size, _, err := image.DecodeConfig(io.LimitReader(f, 1<<20))
	if err != nil || int64(size.Width)*int64(size.Height) > 18_000_000 {
		a.release()
	}
}
func (a *aiAnalyzer) release() {
	a.lastInference = time.Time{}
	if a.clip != nil {
		a.verified = false
		a.clip.close()
		a.clip = nil
	}
	if a.nima != nil {
		a.nima.close()
		a.nima = nil
	}
	if a.cn != nil {
		a.cn.close()
		a.cn = nil
	}
	if a.held {
		<-aiSlot
		a.held = false
	}
}

// Only the worker that owns the native sessions can close them. Check at
// image boundaries, including cached rows that do not need a forward pass.
func (a *aiAnalyzer) releaseIdle(now time.Time) {
	if a.held && (productBusy() && aiPressureApplies(aiStatus()) || aiWaiting.Load() > 0 || !a.lastInference.IsZero() && now.Sub(a.lastInference) >= 3*time.Second) {
		a.release()
	}
}
func (a *aiAnalyzer) settle(begin time.Time) error {
	now := time.Now()
	a.lastInference = now
	a.releaseIdle(now)
	return productAIWait(a.ctx, now.Sub(begin))
}
func (a *aiAnalyzer) close() { a.release(); a.db.close(); dnaFlush() }
func (a *aiAnalyzer) enter() error {
	if !a.held {
		aiWaiting.Add(1)
		defer aiWaiting.Add(-1)
		select {
		case <-a.ctx.Done():
			return a.ctx.Err()
		case aiSlot <- struct{}{}:
			a.held = true
		}
	}
	return a.ctx.Err()
}
func (a *aiAnalyzer) analyze(path, digest string, q qualityResult) (aiResult, error) {
	a.releaseIdle(time.Now())
	var r aiResult
	if err := a.ctx.Err(); err != nil {
		return r, err
	}
	if digest == "" {
		hash, e := curationHash(a.ctx, path)
		if e != nil {
			return r, e
		}
		digest = fmt.Sprintf("%x", hash)
	}
	f, e := aiRead(a.db, digest)
	if e != nil {
		return r, e
	}
	needVision := !aiUnpack(f.Vision, r.Vector[:]) || len(f.Labels) == 0
	excluded := aiExcluded.Load()
	needContour := !a.skipContour && contourMissing(digest) && !sensitivePending(digest) && !aiPrivate.Load() && (excluded == nil || !(*excluded)[catKey(path)]) && !portraitRisk(path, f.Labels) && !vaultHidden(path)
	needPortrait := (a.people || needContour) && (f.People == 0 || f.People == 2 && needContour || a.checkHead && !f.HeadChecked && f.People > 1)
	if needVision || a.needNima && !f.HasNima || needPortrait {
		begin := time.Now()
		a.beforeDecode(path)
		if err := a.enter(); err != nil {
			return r, err
		}
		before, e := os.Stat(path)
		if e != nil {
			return r, e
		}
		// The encoders use different crops. Decode the original once, then
		// release it before allocating any ONNX tensors or waiting for the CPU.
		var center, full []byte
		var peopleTags []string
		e = func() error {
			img, err := renderOpen(path, true)
			if err != nil {
				return err
			}
			defer img.close()
			if needPortrait {
				faces, detectErr := detectSubjects(img)
				if detectErr == nil {
					f.HeadChecked = true
					f.People = uint8(1 + len(faces))
					peopleTags = portraitLabels(faces)
					if len(faces) == 1 && needContour {
						dnaAnalyze(digest, img, faces)
					}
				}
			}
			if needVision {
				center, err = aiCrop(img)
				if err != nil {
					return err
				}
			}
			f.Labels = styleMerge(f.Labels, styleLabels(r.Vector, f.Labels, f.People))
			f.Styled = true
			if a.needNima && !f.HasNima {
				full, err = renderSample(img, img.size.box(), renderSize{224, 224})
			}
			return err
		}()
		if e != nil {
			return r, e
		}
		if needVision {
			if a.clip == nil {
				if !a.verified {
					if e = verifyClip(a.model); e != nil {
						return r, e
					}
					a.verified = true
				}
				a.clip, e = newClipSession(a.model)
				if e != nil {
					return r, e
				}
			}
			v, e := a.clip.vector(center)
			if e != nil {
				return r, e
			}
			f.Vision = aiPack(v[:])
			aiUnpack(f.Vision, r.Vector[:])
			f.Beauty = aiBound(50 + 20*(aiBeauty(v)-5))
			f.Labels = aiClassify(v)
		}
		if len(peopleTags) > 0 {
			f.Labels = portraitExtend(f.Labels, peopleTags)
		}
		if a.needNima && !f.HasNima {
			if a.nima == nil {
				a.nima, e = newNima(nimaPath())
				if e != nil {
					return r, e
				}
			}
			half := [3]float32{.5, .5, .5}
			val, err := a.nima.predict(kitInput(full, half, half))
			if err != nil {
				return r, err
			}
			f.Nima = aiBound(val)
			f.HasNima = true
		}
		if after, err := os.Stat(path); err != nil || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
			return r, errors.New("分析期间图片已更改，请重试。")
		}
		b, e := json.Marshal(f)
		if e != nil {
			return r, e
		}
		if e = a.db.query("INSERT OR REPLACE INTO features(hash,data) VALUES(?,?)", nil, aiFeatureKey(digest), string(b)); e != nil {
			return r, e
		}
		if e = a.settle(begin); e != nil {
			return r, e
		}
	}
	if !f.Styled && portraitTag(f.Labels) {
		f.Labels = styleMerge(f.Labels, styleLabels(r.Vector, f.Labels, f.People))
		f.Styled = true
		raw, err := json.Marshal(f)
		if err != nil {
			return r, err
		}
		if err = a.db.query("INSERT OR REPLACE INTO features(hash,data) VALUES(?,?)", nil, aiFeatureKey(digest), string(raw)); err != nil {
			return r, err
		}
	}
	m := aiMetrics(f, q)
	r.Tags = f.Labels
	r.People = f.People
	r.Aesthetic, r.Technical, r.Fit, r.Composition, r.Color, r.Clean = m.Aesthetic, m.Technical, m.Fit, m.Composition, m.Color, m.Clean
	r.HasNima = m.HasNima
	r.Preference = tasteVectorScore(tasteFor(f.Labels), digest, r.Vector, aiAffinity(f.Labels))
	r.Score = aiMix(m, r.Preference)
	return r, nil
}

func (a *aiAnalyzer) chineseOnly(path, digest string, stamp int64) error {
	a.releaseIdle(time.Now())
	f, e := aiRead(a.db, digest)
	if e != nil {
		return e
	}
	if f.Chinese != "" {
		return nil
	}
	if f.Vision == "" {
		return errors.New("缺少图片特征，请重建 AI 索引。")
	}
	if e = a.enter(); e != nil {
		return e
	}
	if a.cn == nil {
		a.cn, e = newChineseImage(aiKitDir("chinese"))
		if e != nil {
			return e
		}
	}
	begin := time.Now()
	v, e := a.cn.image(path)
	if e != nil {
		return e
	}
	if st, err := os.Stat(path); err != nil || st.ModTime().UnixNano() != stamp {
		return errors.New("图片已更新。")
	}
	f.Chinese = aiPack(v[:])
	b, e := json.Marshal(f)
	if e != nil {
		return e
	}
	if e = a.db.query("INSERT OR REPLACE INTO features(hash,data) VALUES(?,?)", nil, aiFeatureKey(digest), string(b)); e != nil {
		return e
	}
	return a.settle(begin)
}
