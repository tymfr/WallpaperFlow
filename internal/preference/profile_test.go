package preference

import (
	"math"
	"testing"
	"time"
)

func TestProfileImportsAndMissingData(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	s := New(2, now)
	for i := range 6 {
		name, day := "warm", -90
		if i >= 3 {
			day = -180
		}
		if i >= 5 {
			name = "cool"
		}
		s.Observe(0, name, true, now.AddDate(0, 0, day).Unix())
		s.Observe(1, "", true, 0)
	}
	for range 6 {
		s.Observe(0, "cool", false, 0)
	}
	a := s.Axis(0)
	if len(a.Entries) != 2 || a.Favorite != 0 || a.Suggestion != 1 || len(s.Axis(1).Entries) != 0 {
		t.Fatal(a)
	}
	if v, ok := a.Entries[0].Trend(); !ok || math.Abs(v-100./3) > .01 {
		t.Fatal(v, ok)
	}
	if a.Entries[0].Total != (Count{12, 6, 3, 3}) {
		t.Fatal(a)
	}
	for _, test := range []struct {
		tag  string
		sign int
	}{{"warm", 1}, {"cool", -1}} {
		if test.sign*s.Signal([]string{test.tag, ""}, []int{0, 1}) <= 0 {
			t.Fatal(test)
		}
	}
}
func TestProfileGuardrails(t *testing.T) {
	now := time.Now()
	s := New(2, now)
	for i := range 10 {
		s.Observe(0, "cold", i == 0, now.AddDate(0, 0, 1).Unix())
		s.Observe(1, "warm", true, now.Unix())
	}
	for i := range 2 {
		a := s.Axis(i)
		if a.Favorite != -1 || a.Suggestion != -1 {
			t.Fatal(a)
		}
		if _, ok := a.Entries[0].Trend(); ok {
			t.Fatal("trend without dates")
		}
	}
	if s.Signal([]string{"cold", "warm"}, []int{0, 1}) != 0 {
		t.Fatal("insufficient data")
	}
}
