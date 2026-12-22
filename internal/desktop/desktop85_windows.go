package desktop

import (
	"fmt"
	"math"
	"path/filepath"
)

const pairExhibit = pairPalette + 2

// Reward consistency of light and palette across the full installation,
// but choose a different subject rather than adjacent near-identical frames.
func exhibitPair(a, b *catalogRow) int {
	if a == nil || b == nil || a.Digest != "" && a.Digest == b.Digest {
		return 0
	}
	if a.SimilarTo != "" && (a.SimilarTo == b.SimilarTo || a.SimilarTo == b.Path) || b.SimilarTo == a.Path && a.Path != "" {
		return 0
	}
	harmony := smartPairScore(pairHarmony, 1, a, b)
	exposure := max(0, 100-int(math.Abs(a.Brightness-b.Brightness)*160))
	variety := 40
	if pairPerson(a) != pairPerson(b) || pairScenery(a) != pairScenery(b) {
		variety = 100
	}
	return (harmony*4 + exposure*3 + variety*2 + min(100, max(0, b.Quality))) / 10
}

func galleryExhibit(items []CatalogItem) []artShot {
	if privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	seen := make(map[string]bool)
	var out []artShot
	for _, it := range items {
		r, ok := scoreRow(it.Path)
		if !ok || r.Broken || r.Digest == "" || r.Modified != it.Modified || r.Size != it.Size || seen[r.Digest] || vaultHidden(r.Path) || !allowed(r.Path) || !scoreAllowed(r.Path) {
			continue
		}
		s := artShot{path: r.Path, meta: filepath.Base(r.Path), digest: r.Digest, theme: 1}
		if artPermitted(s, 1) {
			out = append(out, s)
			seen[r.Digest] = true
		}
	}
	return out
}
func startGalleryExhibit() error {
	shots := galleryExhibit(galleryBatch())
	if len(shots) < 2 {
		return fmt.Errorf("%s", iqText("请选择至少两张不同且符合轮换和隐私条件的照片。", "Select at least two distinct photos allowed by rotation and privacy settings."))
	}
	opt := autoEngine.rules.Art.normalized()
	opt.Theme = 1
	opt.Mirror = false
	opt.Info = false
	opt.Clock = false
	opt.Date = false
	opt.Music = ""
	return artLaunch(shots, opt, artScreenBoxes(), false, false, true)
}
func init() {
	for zh, en := range map[string]string{"画展 · 同光异景": "Exhibition · Light and variety", "作品精选": "Showcase", "优先高评分和高清晰度作品": "Favor highly rated and detailed images", "图标在两侧": "Icons on both sides", "本屏搭配与主体避让": "Pairing and subject framing", "低于轮换门槛或未评分": "Score floor / missing rating"} {
		english[zh] = en
	}
}
