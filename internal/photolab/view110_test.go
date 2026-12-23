package photolab

import (
	"math"
	"strings"
	"testing"
)

func near110(t *testing.T, got, want float64) {
	t.Helper()
	if !(math.Abs(got-want) < 1e-6) {
		t.Fatalf("got %.10g want %.10g", got, want)
	}
}

// Forward-project real-world positions into a centred 3:2 frame before
// inverting them. These fixtures are independent of the inverse functions.
func TestView110Reprojection(t *testing.T) {
	for _, s := range []struct {
		f, d, cam, subject, pitch float64
		portrait                  bool
	}{
		{50, 500, 90, 180, 0, false},
		{35, 420, 50, 175, 6, false},
		{85, 720, 140, 165, -4, true},
		{50, 600, 210, 160, -12, false},
		{70, 650, 170, 170, -7, false},
		{50, 550, 270, 130, -20, false},
	} {
		in := ViewInput{Width: 3600, Height: 2400, SubjectCM: s.subject, UseBounds: true, UseHorizon: true, Azimuth: 30}
		film := 24.
		if s.portrait {
			film = 36
			in.Width, in.Height = in.Height, in.Width
		}
		sin, cos := math.Sincos(s.pitch * math.Pi / 180)
		project := func(y float64) float64 {
			dy := y - s.cam
			return 100 * (.5 - (s.f/film)*(dy*cos-s.d*sin)/(dy*sin+s.d*cos))
		}
		in.TopPct, in.BottomPct = project(s.subject), project(0)
		in.HorizonPct = 100 * (.5 + (s.f/film)*sin/cos)
		for _, manual := range []bool{false, true} {
			if manual {
				in.CameraCM = s.cam
				in.UseHorizon = false
			}
			p, err := EstimateView(EXIF{Equivalent: s.f}, Vision{}, in)
			if err != nil || !p.HasDistance || !p.HasCamera || !p.HasPitch || !p.HasHorizon {
				t.Fatal(in, p, err)
			}
			near110(t, p.Pitch, s.pitch)
			near110(t, p.Distance, s.d/100)
			near110(t, p.CameraCM, s.cam)
			near110(t, p.LeftM, s.d/200)
			near110(t, p.ForwardM, s.d*math.Sqrt(3)/200)
			near110(t, p.HorizonPct, in.HorizonPct)
		}
	}
}

func TestView110InsufficientEvidence(t *testing.T) {
	ex := EXIF{Focal: 50, Distance: 3}
	v := Vision{X: .4, Confidence: .7, Top: .2, Bottom: .9, Cols: 32, Rows: 24}
	in := ViewInput{SubjectCM: 165}
	p, e := EstimateView(ex, v, in)
	if e != nil || p.Equivalent != 0 || p.HasPitch || p.HasDistance || p.HasCamera || !p.HasBounds {
		t.Fatal(p, e)
	}
	in.Equivalent = 35
	in.UseHorizon = true
	in.HorizonPct = 40
	p, e = EstimateView(ex, v, in)
	if e != nil || p.HasDistance || p.HasCamera || !p.HasPitch || p.Pitch >= 0 {
		t.Fatal(p, e)
	}
	in.UseBounds = true
	in.TopPct, in.BottomPct = 5, 95
	in.UseHorizon = false
	p, e = EstimateView(ex, v, in)
	if e != nil || !p.HasDistance || p.HasCamera || p.HasPitch || !strings.Contains(p.Confidence, "平拍") {
		t.Fatal(p, e)
	}
	in.UseHorizon = true
	in.HorizonPct = 105
	p, e = EstimateView(ex, v, in)
	if e != nil || p.HasDistance || p.HasCamera || !p.HasPitch || !strings.Contains(strings.Join(p.Limits, ""), "同层") {
		t.Fatal(p, e)
	}
	in.CameraCM = 70
	p, e = EstimateView(ex, v, in)
	if e != nil || !p.HasDistance || !p.HasCamera || p.HorizonPct == 105 {
		t.Fatal(p, e)
	}
	near110(t, p.CameraCM, 70)
}

func TestView110HorizonEvidence(t *testing.T) {
	in := ViewInput{Width: 3600, Height: 2400, Equivalent: 40}
	v := Vision{Lines: []Segment{{.1, .55, .9, .65, .8}, {0, .1, .2, .1, 1}}}
	p, e := EstimateView(EXIF{Equivalent: 85}, v, in)
	if e != nil || !p.HasRoll || !p.HasPitch || p.Pitch <= 0 || p.Roll <= 0 || p.Equivalent != 40 {
		t.Fatal(p, e)
	}
	near110(t, p.HorizonPct, 60)
	v.Lines = append(v.Lines, Segment{0, .3, .9, .3, .75})
	p, e = EstimateView(EXIF{}, v, in)
	if e != nil || p.HasHorizon || p.HasRoll || p.HasPitch {
		t.Fatal(p, e)
	}
	in.UseHorizon = true
	in.HorizonPct = 50
	p, e = EstimateView(EXIF{}, v, in)
	if e != nil || !p.HasPitch || p.HasRoll || p.Pitch != 0 {
		t.Fatal(p, e)
	}
}

func TestView110VerticalEvidence(t *testing.T) {
	// Upright lines converge at x=.5 and y= -17/6 (y relative to frame
	// centre equals -2 in focal units), giving a horizon y= .5+ .5/.6.
	in := ViewInput{Width: 3000, Height: 2000, Equivalent: 40}
	var v Vision
	for _, x := range []float64{.12, .42, .8} {
		dx := (x - .5) * .4 * .30
		v.Lines = append(v.Lines, Segment{x - dx, .1, x + dx, .9, .85})
	}
	p, e := EstimateView(EXIF{}, v, in)
	if e != nil || !p.HasPitch || !p.HasHorizon {
		t.Fatal(p, e)
	}
	near110(t, p.Pitch, math.Atan(.5)*180/math.Pi)
	near110(t, p.HorizonPct, 100*(.5+.5/.6))
	v.Lines = append(v.Lines, Segment{0, .6, 1, .6, .95})
	p, e = EstimateView(EXIF{}, v, in)
	if e != nil || p.HasPitch || p.HasHorizon {
		t.Fatal("conflicting evidence", p, e)
	}
}

func TestView110InvalidInput(t *testing.T) {
	for i, in := range []ViewInput{
		{SubjectCM: math.Inf(1)}, {Azimuth: 181}, {Equivalent: math.NaN()}, {CameraCM: -1},
		{UseBounds: true, TopPct: 90, BottomPct: 10}, {UseBounds: true, TopPct: 90, BottomPct: 90.05},
		{UseHorizon: true, HorizonPct: math.NaN()}, {UseHorizon: true, HorizonPct: 310},
		{Width: 300, Height: 200, CameraCM: 180, SubjectCM: 10, UseBounds: true, TopPct: 10, BottomPct: 90, Equivalent: 24},
	} {
		if p, e := EstimateView(EXIF{}, Vision{}, in); e == nil {
			t.Errorf("%d accepted %#v", i, p)
		}
	}
}
