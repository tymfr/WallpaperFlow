package photolab

import (
	"math"
	"strings"
	"testing"
)

func TestCoachOptics(t *testing.T) {
	k := Kit{Camera: "Camera", Lens: "Prime", Crop: 1, Min: 50, Max: 50, Wide: 1.8}
	s := Setup{50, 2, 2}
	o, err := Simulate(k, s)
	if err != nil || math.Abs(o.Horizontal-39.598) > 0.01 || o.Equivalent != 50 || math.Abs(o.Width-1.404) > 0.0001 || math.Abs(o.Near-1.911) > 0.002 || math.Abs(o.Far-2.098) > 0.002 || math.Abs(o.Hyperfocal-41.717) > 0.001 {
		t.Fatalf("unexpected 50 mm result %v %v", o, err)
	}
	s.Aperture = 8
	stopped, err := Simulate(k, s)
	if err != nil || stopped.Near >= o.Near || stopped.Far <= o.Far {
		t.Fatal("stopping down should increase DOF")
	}
	s.Distance = 12
	far, err := Simulate(k, s)
	if err != nil || !math.IsInf(far.Far, 1) || !strings.Contains(far.Span(), "∞") {
		t.Fatal("hyperfocal", far)
	}
	k.Crop = 1.5
	c, err := Simulate(k, s)
	if err != nil || c.Equivalent != 75 || c.Horizontal >= o.Horizontal {
		t.Fatal("sensor", c)
	}
	for _, invalid := range []Setup{{51, 2, 2}, {50, 1, 3}, {50, 2, .05}, {50, math.NaN(), 1}, {50, 2, math.Inf(1)}} {
		if _, err := Simulate(k, invalid); err == nil {
			t.Fatal("accepted", invalid)
		}
	}
}
func TestCoachKitMatch(t *testing.T) {
	gear := []Kit{{"A", "normal", "", 1, 50, 50, 1.4}, {"B", "zoom", "", 1.5, 50, 100, 2.8}, {"C", "long", "", 1, 135, 135, 5.6}}
	ex := EXIF{Equivalent: 135, Focal: 135, Aperture: 2, Distance: 5}
	if i := Recommend(gear, ex); i != 1 {
		t.Fatal("expected zoom matching field of view and closer aperture", i)
	}
	s := Suggest(gear[1], ex)
	if s.Focal != 90 || s.Distance != 5 || s.Aperture != 2.8 {
		t.Fatal("clamp zoom and aperture", s)
	}
	if ratio := MatchNote(gear[0], ex, Suggest(gear[0], ex)); !strings.Contains(ratio, "0.37") {
		t.Fatal(ratio)
	}
	ex.Equivalent = 0
	if s := Suggest(gear[1], ex); s.Focal != 100 || !strings.Contains(MatchNote(gear[1], ex, s), "缺少") {
		t.Fatal("unknown sensor", s)
	}
	if Recommend([]Kit{{}}, ex) != -1 {
		t.Fatal("invalid gear recommended")
	}
}
func TestCoachAnswers(t *testing.T) {
	v := Vision{Cols: 10, Composition: "三分法", Light: "左侧较亮", Tone: "暖调", X: 1. / 3, Y: .6, Confidence: .65}
	ex := EXIF{Camera: "Test", Focal: 85, Aperture: 2}
	k := Kit{"A", "85", "反光板", 1, 85, 85, 1.8}
	for question, want := range map[string]string{
		"为什么构图好看": "33%", "灯光怎么布置": "反光板", "虚化": "景深范围", "RAW调色": "暖调", "抓拍参数": "1/1000", "用我的镜头复拍": "缺少原片等效焦距", "原片用的相机": "Test", "hello": "离线教练",
	} {
		if a := Answer(question, ex, v, k, Suggest(k, ex)); !strings.Contains(a, want) {
			t.Fatal(question, a)
		}
	}
	if a := Answer("EXIF", EXIF{}, Vision{}, k, Suggest(k, EXIF{})); !strings.Contains(a, "缺少") || strings.Contains(a, "85") {
		t.Fatal("fabricated EXIF", a)
	}
}
