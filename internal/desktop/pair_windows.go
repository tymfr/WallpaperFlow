package desktop

import (
	"math"
	"path/filepath"
	"slices"
	"strings"
)

const (
	pairSeries = 7 + iota
	pairScene
	pairHarmony
	pairPortrait
	pairExplore
)

// Monitors are enumerated from left to right. Windows puts the primary
// display at the virtual desktop origin, even when it is on the right.
func pairPrimary() int {
	for i, m := range displays.screens {
		if m.bounds.Left == 0 && m.bounds.Top == 0 {
			return i
		}
	}
	return 0
}
func pairPerson(r *catalogRow) bool {
	return r.AI != nil && r.AI.People > 1 || portraitTag(r.AutoTags) || portraitTag(r.Tags) || portraitTag([]string{r.Predicted, r.Category})
}
func pairScenery(r *catalogRow) bool {
	if pairPerson(r) {
		return false
	}
	for _, tag := range []string{"风景", "自然风景", "山川", "雪山", "湖泊", "河流", "瀑布", "海洋", "海边", "森林", "草原", "沙漠", "田园", "天空", "云海", "星空", "银河", "极光", "城市", "建筑", "日出", "日落", "雪景"} {
		if r.Predicted == tag || r.Category == tag || slices.Contains(r.Tags, tag) || slices.Contains(r.AutoTags, tag) {
			return true
		}
	}
	return false
}
func smartPairScore(mode, slot int, first, item *catalogRow) int {
	switch mode {
	case pairPortrait:
		if slot == pairPrimary() && pairPerson(item) || slot != pairPrimary() && pairScenery(item) {
			return 100
		}
		return 0
	case pairExplore:
		favorite := pathIndex(prefs.Favorites, item.Path) >= 0
		if slot == pairPrimary() {
			if favorite {
				return 100
			}
		} else if !favorite {
			return max(1, 100-min(99, item.Plays*10))
		}
		return 0
	}
	if first == nil || slot == 0 {
		return 0
	}
	color := linkScore(3, monitor{}, first.CatalogItem, item.CatalogItem)
	distance := catDistance(first, item)
	switch mode {
	case pairSeries:
		// A series is approximated from composition, palette and shoot metadata.
		// Never claim that two people are the same person.
		if pairPerson(first) != pairPerson(item) || distance < .018 || distance > .39 {
			return 0
		}
		related := first.Camera != "" && first.Camera == item.Camera && len(first.Captured) >= 10 && strings.HasPrefix(item.Captured, first.Captured[:10])
		if !related && !strings.EqualFold(filepath.Dir(first.Path), filepath.Dir(item.Path)) && color < 80 {
			return 0
		}
		contrast := max(0, 100-int(370*math.Abs(distance-.12)))
		if related {
			contrast = min(100, contrast+20)
		}
		return (contrast*2 + color) / 3
	case pairScene:
		if distance < .08 {
			return 0
		}
		subject := max(linkScore(2, monitor{}, first.CatalogItem, item.CatalogItem), aiPairScore(2, slot, 2, first, item))
		if pairPerson(first) && pairPerson(item) || pairScenery(first) && pairScenery(item) {
			subject = max(subject, 80)
		}
		if subject == 0 {
			return 0
		}
		return (subject*2 + min(100, int(distance*340))) / 3
	case pairPalette + 1:
		temperature := func(s string) float64 {
			var r, b int
			if len(s) != 7 || s[0] != '#' {
				return 0
			}
			for _, i := range []int{1, 2, 5, 6} {
				ch := s[i]
				var n int
				switch {
				case ch >= '0' && ch <= '9':
					n = int(ch - '0')
				case ch >= 'a' && ch <= 'f':
					n = int(ch-'a') + 10
				case ch >= 'A' && ch <= 'F':
					n = int(ch-'A') + 10
				default:
					return 0
				}
				if i < 3 {
					r = r*16 + n
				} else {
					b = b*16 + n
				}
			}
			return float64(r - b)
		}
		a, b := temperature(first.Dominant), temperature(item.Dominant)
		if a*b >= 0 {
			return 0
		}
		return min(100, int(45+math.Abs(a-b)*.16))
	case pairHarmony, pairPalette:
		if color == 0 {
			return 0
		}
		light := 100 - int(100*math.Abs(first.Brightness-item.Brightness))
		return max(0, min(100, (color*3+light)/4))
	}
	return 0
}
func currentPairScore() (int, bool) {
	if privateMode() || vaultLocked() || mirrorMode() || panoramaActive() {
		return 0, false
	}
	mode := aiPairMode()
	if mode == 0 {
		mode = pairHarmony
	}
	c := catalogLive.Load()
	panels := flowPanels()
	if c == nil || len(panels) < 2 {
		return 0, false
	}
	paths := make([]string, len(panels))
	for i := range paths {
		paths[i] = flowPath(flowPanelIndex(i))
		if paths[i] == "" || vaultHidden(paths[i]) {
			return 0, false
		}
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	first := c.rows[catKey(paths[0])]
	if first == nil || first.Broken {
		return 0, false
	}
	sum, count := 0, 0
	for i, p := range paths {
		row := c.rows[catKey(p)]
		if row == nil || row.Broken {
			return 0, false
		}
		slot, n := i, len(paths)
		if mode == pairPortrait || mode == pairExplore || mode == 6 {
			slot, n = flowPanelIndex(i), len(displays.screens)
		} else if i == 0 {
			continue
		}
		if mode == pairPalette || mode == pairExhibit || mode >= pairPerson105 {
			sum += pairGroupScore(mode, slot, paths[:i], c, first, row)
		} else {
			sum += aiPairScore(mode, slot, n, first, row)
		}
		count++
	}
	return sum / max(1, count), count > 0
}

func init() {
	for zh, en := range map[string]string{"同系列 · 不同构图": "Same series, new composition", "同主题 · 不同场景": "Same theme, different scene", "色彩和谐": "Color harmony", "主屏人像 · 副屏风景": "Portrait + landscape", "主屏收藏 · 副屏探索": "Favorite + discovery", "搭配分": "Match", "只换此屏": "Change this screen", "调整比例": "Resize", "等分": "Equal", "突出选中屏幕": "Emphasize selected", "按显示器比例": "By monitor aspect", "搭配策略": "Pairing"} {
		english[zh] = en
	}
}
