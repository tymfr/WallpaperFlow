package desktop

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestQuickPick(t *testing.T) {
	base, f := jobsFixture(t)
	for _, bad := range []string{"0", "-1", "1000001", "abc"} {
		if _, err := quickSpec(f.Source, f.Destination, quickDesktop, bad, false); err == nil {
			t.Fatal(bad)
		}
	}
	for _, mode := range []int{quickDesktop, quickShoot} {
		for _, input := range []string{"", "  "} {
			spec, err := quickSpec(f.Source, f.Destination, mode, input, true)
			if err != nil || spec.MaxPicks != 0 || !spec.pickRanked() || !spec.Series {
				t.Fatal(spec, err)
			}
		}
	}
	s, err := quickSpec(f.Source, f.Destination, quickShoot, "", false)
	if err != nil {
		t.Fatal(err)
	}
	s.Destination, err = shootingFolder(f.Destination)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 180, 320))
	for y := range 320 {
		for x := range 180 {
			img.SetRGBA(x, y, color.RGBA{byte(35 * x), byte(25 * y), byte(7*x + y), 255})
		}
	}
	for _, name := range []string{"DSC01.png", "DSC02.png"} {
		file, err := os.Create(filepath.Join(s.Source, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, img); err != nil {
			t.Fatal(err)
		}
		file.Close()
	}
	if stats := jobTestRun(t, base, s, "123"); stats.Copied != 1 || stats.Failed != 0 {
		t.Fatal(stats)
	}
	r := jobRecord{}
	if shootingIssue(r) == "" {
		t.Fatal("blur")
	}
	r.Quality.Parts[1] = 90
	r.AI = &pickDetail{Tags: []string{"人像"}}
	if shootingIssue(r) == "" {
		t.Fatal("unknown eyes")
	}
}
