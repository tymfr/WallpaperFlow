package desktop

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"photo-rotator/internal/intent"
)

func TestMergeTaste110Files(t *testing.T) {
	for _, prefer := range []bool{false, true} {
		t.Run(fmt.Sprintf("preferIncoming=%v", prefer), func(t *testing.T) {
			deskSession(t)
			protected := localProtection.Swap(true)
			defer localProtection.Store(protected)
			write := func(name string, value any) {
				t.Helper()
				if e := atomicJSON(dataPath(name), value); e != nil {
					t.Fatal(e)
				}
			}
			const keyA = "1234567890abcdef"
			const keyB = "fedcba0987654321"
			const travel = "旅拍"
			local := tasteFile{Profile: travel, ProfileKey: keyA, Ratings: []photoRating{{Digest: "picture", Score: 72}, {Digest: "local", Score: 63}}, Profiles: map[string]tasteFile{
				taste5Default: {Profile: taste5Default, Ratings: []photoRating{{Digest: "d", Score: 16}}},
			}}
			src := tasteFile{Ratings: []photoRating{{Digest: "d", Score: 17}}, Profiles: map[string]tasteFile{
				travel: {Profile: travel, ProfileKey: keyB, Ratings: []photoRating{{Digest: "picture", Score: 94}, {Digest: "import", Score: 91}}},
				"山野":   {Profile: "山野", ProfileKey: "8888000000000001"},
			}}
			prefixA, prefixB := taste5Prefix(local), taste5Prefix(src.Profiles[travel])
			write("taste.json", local)
			write("ai-settings.json", aiSettings{Auto: true, Pair: 2, Revision: 9, Affinity: map[string]int{prefixA + "日出": 5, "home": 7}})
			write("dna.json", dnaConfig{Enabled: true, Weights: [8]int{2}})
			ev := intent.Event{Kind: intent.View, Profile: keyA, Features: []string{"forest"}, Day: 22000}
			write(adaptiveFile, intent.Model{Paused: true, Events: []intent.Event{ev}})
			a, e := sealTaste(src, [8]int{-1}, map[string]int{prefixB + "日出": 7, prefixB + "人像": 4, "new": 6})
			if e != nil {
				t.Fatal(e)
			}
			ev.Profile = keyB
			a.Payload.Files[adaptiveFile], e = json.Marshal(intent.Model{Events: []intent.Event{ev, ev}})
			if e != nil {
				t.Fatal(e)
			}
			files, n, e := mergeTaste110(appBase, a.Payload, prefer)
			if e != nil || n != 2 {
				t.Fatalf("conflicts=%d, error=%v", n, e)
			}
			var unchanged tasteFile
			if e := readJSON("taste.json", &unchanged); e != nil || !reflect.DeepEqual(unchanged, local) {
				t.Fatal("preview modified local file", e)
			}
			var merged tasteFile
			var ai aiSettings
			var dna dnaConfig
			var adaptive intent.Model
			decode := func(name string, out any) {
				t.Helper()
				if e := json.Unmarshal(files[name], out); e != nil {
					t.Fatal(e)
				}
			}
			decode("taste.json", &merged)
			decode("ai-settings.json", &ai)
			decode("dna.json", &dna)
			decode(adaptiveFile, &adaptive)
			if !validTransfer(merged) || merged.Profile != travel || merged.ProfileKey != keyA || len(merged.Profiles) != 2 || len(merged.Ratings) != 3 {
				t.Fatal(merged)
			}
			want, wantAffinity, wantWeight := 72, 5, 2
			if prefer {
				want, wantAffinity, wantWeight = 94, 7, -1
			}
			if !slices.Contains(merged.Ratings, photoRating{Digest: "picture", Score: want}) {
				t.Fatal(merged.Ratings)
			}
			if ai.Pair != 2 || !ai.Auto || ai.Revision != 10 || ai.Affinity[prefixA+"日出"] != wantAffinity || ai.Affinity[prefixA+"人像"] != 4 || ai.Affinity["home"] != 7 || ai.Affinity["new"] != 6 || len(ai.Affinity) != 4 {
				t.Fatal(ai)
			}
			if !dna.Enabled || dna.Weights[0] != wantWeight {
				t.Fatal(dna)
			}
			if !adaptive.Paused || len(adaptive.Events) != 2 || adaptive.Events[0].Profile != keyA || adaptive.Events[1].Profile != keyA {
				t.Fatal(adaptive)
			}
			for name, value := range files {
				write(name, value)
			}
			again, _, e := mergeTaste110(appBase, a.Payload, prefer)
			if e != nil || !reflect.DeepEqual(again, files) {
				t.Fatal("repeat import changed payload", e)
			}
		})
	}
}

func TestMergeTaste110FreshAndInvalid(t *testing.T) {
	deskSession(t)
	protected := localProtection.Swap(true)
	defer localProtection.Store(protected)
	src := tasteFile{Profile: "纪实", ProfileKey: "1234567812345678", Ratings: []photoRating{{Digest: "future", Score: 77}}}
	a, e := sealTaste(src, [8]int{2}, nil)
	if e != nil {
		t.Fatal(e)
	}
	base := t.TempDir()
	files, n, e := mergeTaste110(base, a.Payload, false)
	if e != nil || n != 0 || len(files) != 3 {
		t.Fatal(e, n)
	}
	var inherited tasteFile
	if e = json.Unmarshal(files["taste.json"], &inherited); e != nil || !reflect.DeepEqual(inherited, src) {
		t.Fatal(e, inherited)
	}
	var ai aiSettings
	if e = json.Unmarshal(files["ai-settings.json"], &ai); e != nil || ai.Auto || !ai.Battery || !ai.Fullscreen || !ai.Economy {
		t.Fatal(ai, e)
	}
	if e = os.WriteFile(filepath.Join(base, "taste.json"), []byte("{"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, _, e = mergeTaste110(base, a.Payload, true); e == nil {
		t.Fatal("accepted broken destination")
	}
	a.Payload.Files["dna.json"] = json.RawMessage(`{"Enabled":true}`)
	if _, _, e = mergeTaste110(t.TempDir(), a.Payload, false); e == nil {
		t.Fatal("accepted permission change")
	}
}

func TestMergeTaste110Boundaries(t *testing.T) {
	local := tasteFile{Profiles: map[string]tasteFile{}}
	for i := 1; i <= 7; i++ {
		name := fmt.Sprint(i)
		local.Profiles[name] = tasteFile{Profile: name, ProfileKey: fmt.Sprintf("%016x", i)}
	}
	if _, _, _, e := mergeProfiles110(local, tasteFile{Profile: "额外"}, false); e == nil {
		t.Fatal("profile limit ignored")
	}
	src := tasteFile{Ratings: []photoRating{{Digest: "duplicate"}, {Digest: "duplicate"}}}
	if _, _, _, e := mergeProfiles110(local, src, false); e == nil {
		t.Fatal("invalid rating index")
	}
	local = tasteFile{Profile: "A", ProfileKey: "abc"}
	if _, _, _, e := mergeProfiles110(local, tasteFile{Profile: "B", ProfileKey: "abc"}, true); e == nil {
		t.Fatal("two profiles shared a private key")
	}
}

func TestMergeTaste110Samples(t *testing.T) {
	local := tasteFile{
		Answers: []tasteAnswer{{Left: "a", Right: "b", Choice: tasteLeft}},
		Daily:   []tasteAnswer{{Left: "f", Right: "g", Choice: tasteBoth}},
		Day:     "2026-01-02", Predictions: [3][]int{{1}, nil, {1}},
		Six: &taste6Prefs{Samples: map[string]int{"a": 85}, Excluded: map[string]bool{"b": true}},
	}
	src := tasteFile{
		Answers: []tasteAnswer{{Left: "b", Right: "a", Choice: tasteLeft}, {Left: "c", Right: "d", Choice: tasteRight}},
		Daily:   []tasteAnswer{{Left: "x", Right: "z", Choice: tasteLeft}},
		Day:     "2026-01-01", Predictions: [3][]int{{-1, -1}, nil, {-1}},
		Six: &taste6Prefs{Samples: map[string]int{"b": 85, "c": 85}, Excluded: map[string]bool{"a": true}},
	}
	merged, _ := profileUnion110(local, src, false)
	if len(merged.Answers) != 2 || merged.Answers[1] != local.Answers[0] || !slices.Equal(merged.Predictions[0], []int{-1, 1}) {
		t.Fatal(merged.Answers, merged.Predictions)
	}
	if len(merged.Daily) != 2 || merged.DailyStart != 1 || merged.Day != local.Day || merged.Daily[1] != local.Daily[0] || !slices.Equal(merged.Predictions[2], []int{-1, 1}) {
		t.Fatal(merged.Daily, merged.Predictions)
	}
	if merged.Six.Samples["a"] != 85 || merged.Six.Samples["b"] != 0 || merged.Six.Samples["c"] != 85 || !merged.Six.Excluded["b"] || merged.Six.Excluded["a"] {
		t.Fatal(merged.Six)
	}
	for i := 0; i < tasteRounds; i++ {
		local.Answers = append(local.Answers, tasteAnswer{Left: "x", Right: fmt.Sprint(i), Choice: tasteLeft})
	}
	merged, _ = profileUnion110(local, src, true)
	if len(merged.Answers) != tasteRounds || merged.Answers[tasteRounds-1] != src.Answers[1] {
		t.Fatal("training limit")
	}
}

func TestMergeTaste110NoopPreservesLegacySamples(t *testing.T) {
	// Legacy archives have no predictions. Merging with themselves must
	// leave that distinction intact and preserve repeated historical votes.
	src := tasteFile{Day: "2026-08-10", Daily: []tasteAnswer{{Left: "a", Right: "b", Choice: tasteLeft}, {Left: "a", Right: "b", Choice: tasteLeft}}}
	for _, prefer := range []bool{false, true} {
		first, _, _, err := mergeProfiles110(tasteFile{}, src, prefer)
		if err != nil {
			t.Fatal(err)
		}
		next, _, n, err := mergeProfiles110(first, src, prefer)
		if err != nil || n != 0 || !reflect.DeepEqual(src, next) {
			t.Fatal(err, next)
		}
	}
}
func TestMergeTaste110ModelsAndEvents(t *testing.T) {
	a, b := &taste6Model{Version: 1}, &taste6Model{Version: 2}
	first := tasteFile{Six: &taste6Prefs{Current: a}}
	second := tasteFile{Six: &taste6Prefs{Current: b}}
	merged, _ := profileUnion110(first, second, true)
	if merged.Six.Current != b || merged.Six.Previous != a || second.Six.Previous != nil {
		t.Fatal(merged.Six)
	}
	preferred := make([]intent.Event, intent.MaxSamples-1)
	for i := range preferred {
		preferred[i] = intent.Event{Day: int64(i + 1), Kind: intent.View, Features: []string{"forest"}}
	}
	other := []intent.Event{{Day: 1000, Kind: intent.Pause, Features: []string{"forest"}}, {Day: 1001, Kind: intent.View, Features: []string{"forest"}}}
	all := eventUnion110(preferred, other)
	if len(all) != intent.MaxSamples || all[0].Day != 1001 || !reflect.DeepEqual(all, eventUnion110(all, other)) {
		t.Fatal("retention and repeat import")
	}
}
