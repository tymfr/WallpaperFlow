package desktop

import (
	"photo-rotator/internal/intent"
	"slices"
	"time"
)

// Only the UI thread tracks recent visits. Never persist paths or digests.
// An intentional zoom takes precedence over a quick skip of the same frame.
type salonVisit struct {
	digest string
	at     time.Time
	zoomed bool
}

var salonVisits struct {
	profile string
	recent  []salonVisit
}

func clearVisits() { salonVisits.profile = ""; salonVisits.recent = nil }

func viewerLearning(path, event string, elapsed time.Duration) {
	if !learningAllowed() {
		clearVisits()
		return
	}
	if event != "open" && event != "zoom" && event != "next" {
		return
	}
	r := learningRow(path)
	if r == nil {
		return
	}
	key := tasteCurrent().ProfileKey
	if salonVisits.profile != key {
		clearVisits()
		salonVisits.profile = key
	}
	now := time.Now()
	v := salonVisits.recent
	idx := slices.IndexFunc(v, func(a salonVisit) bool { return a.digest == r.Digest })
	if event == "open" {
		if idx >= 0 {
			if idx != len(v)-1 && now.Sub(v[idx].at) < time.Hour {
				adaptiveRecord(r, intent.Revisit)
			}
			v = slices.Delete(v, idx, idx+1)
		}
		if len(v) >= 96 {
			v = slices.Delete(v, 0, 1)
		}
		salonVisits.recent = append(v, salonVisit{digest: r.Digest, at: now})
		return
	}
	if idx < 0 || v[idx].zoomed {
		return
	}
	if event == "zoom" {
		v[idx].zoomed = true
		adaptiveRecord(r, intent.Zoom)
	} else if elapsed >= 400*time.Millisecond && elapsed < 3*time.Second {
		adaptiveRecord(r, intent.Skip)
	}
}
func learningAllowed() bool {
	s := adaptive.Load()
	return s != nil && !s.model.Paused && !privateMode() && vaultGalleryAllowed()
}
func learningRow(path string) *catalogRow {
	c := catalogLive.Load()
	if c == nil || !learningAllowed() {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	r := c.rows[catKey(path)]
	if !adaptiveUsable(r) {
		return nil
	}
	copy := *r
	copy.CatalogItem = catItem(r)
	return &copy
}
func recordViewerSignal(path string, kind int) {
	if r := learningRow(path); r != nil {
		adaptiveRecord(r, kind)
	}
}
func recordRatingSignal(path string, score int) {
	if score >= 60 && score < 95 {
		recordViewerSignal(path, intent.Rated)
	}
	if score >= 95 {
		recordViewerSignal(path, intent.HighRating)
	}
	if score < 60 {
		recordViewerSignal(path, intent.Negative)
	}
}
