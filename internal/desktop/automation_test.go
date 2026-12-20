package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

func ruleClock(day, hour, minute int) time.Time {
	return time.Date(2026, 12, day, hour, minute, 0, 0, time.FixedZone("CST", 8*60*60))
}

func TestAutomationSchedule(t *testing.T) {
	cases := []struct {
		day, h, m  int
		start, end string
		week       uint8
		want       bool
	}{
		{18, 9, 0, "09:00", "18:00", 31, true},
		{18, 8, 59, "09:00", "18:00", 31, false},
		{18, 18, 0, "09:00", "18:00", 31, false},
		{19, 9, 0, "09:00", "18:00", 31, false},
		{18, 22, 0, "22:00", "07:00", 16, true},
		{19, 6, 59, "22:00", "07:00", 16, true},
		{19, 7, 0, "22:00", "07:00", 16, false},
		{19, 2, 0, "22:00", "07:00", 32, false},
		{21, 0, 30, "23:59", "00:31", 64, true},
		{20, 15, 0, "00:00", "00:00", 64, true},
		{21, 0, 0, "00:00", "00:00", 64, false},
	}
	for _, tc := range cases {
		s := ruleTime{true, tc.week, tc.start, tc.end}
		if got := s.matches(ruleClock(tc.day, tc.h, tc.m)); got != tc.want {
			t.Errorf("%+v got %v", tc, got)
		}
		s.Enabled = false
		if s.matches(ruleClock(tc.day, tc.h, tc.m)) {
			t.Fatal("disabled schedule fired")
		}
	}
	for _, invalid := range []string{"", "8:00", "00:60", "24:00", "00.00", "12:3a", "yes"} {
		if parseRuleTime(invalid) != -1 {
			t.Errorf("invalid time %q", invalid)
		}
	}
}

func TestAutomationPrecedence(t *testing.T) {
	rules := defaultRules()
	in := ruleInputs{Now: ruleClock(18, 10, 5), Foreground: "VIDEO.EXE", Screens: 3, Full: true, Remote: true, Battery: true, Projection: true, Presenting: true, RunningMatch: true}
	if !reflect.DeepEqual(rules.resolve(in), AutomationPlan{}) {
		t.Fatal("default policy changed normal rotation")
	}
	rules.Mode = 1
	if plan := rules.resolve(in); plan.Name != "工作" || plan.Minutes != 30 || plan.Paused {
		t.Fatal(plan)
	}
	rules.Scenes[2].Foreground = "other.exe；Video.EXE"
	rules.Scenes[2].Dirs = []string{t.TempDir()}
	plan := rules.resolve(in)
	if plan.Name != "欣赏" || !plan.Favorites || !plan.Fade || plan.Minutes != 1 {
		t.Fatal(plan)
	}
	plan.Dirs[0] = "changed"
	if rules.Scenes[2].Dirs[0] == "changed" {
		t.Fatal("scene paths aliased")
	}
	rules.Mode = 5
	if p := rules.resolve(in); p.Name != "夜间" || p.Brightness != 55 {
		t.Fatal(p)
	}
	rules.Mode = 6
	if p := rules.resolve(in); !p.Paused || !p.Safe || !p.Mirror {
		t.Fatal(p)
	}
	rules.Mode = 7
	if p := rules.resolve(in); !p.Paused || p.Safe {
		t.Fatal(p)
	}
	rules.Mode = 1
	in.Foreground = "notvideo.exe"
	in.Now = ruleClock(19, 16, 0)
	if !reflect.DeepEqual(rules.resolve(in), AutomationPlan{}) {
		t.Fatal("should resume regular playback")
	}
}

func TestAutomationConditionsAndRecovery(t *testing.T) {
	tests := []struct {
		condition string
		enable    func(*automationRules)
		match     ruleInputs
		safe      bool
	}{
		{"full", func(r *automationRules) { r.PauseFull = true }, ruleInputs{Full: true}, false},
		{"presentation", func(r *automationRules) { r.PausePPT = true }, ruleInputs{Full: true, Foreground: "POWERPNT.EXE"}, false},
		{"system presentation", func(r *automationRules) { r.PausePPT = true }, ruleInputs{Presenting: true}, false},
		{"video", func(r *automationRules) { r.PauseVideo = true }, ruleInputs{Full: true, Foreground: "vlc.exe"}, false},
		{"battery", func(r *automationRules) { r.PauseBattery = true }, ruleInputs{Battery: true}, false},
		{"remote", func(r *automationRules) { r.PauseRemote = true }, ruleInputs{Remote: true}, false},
		{"specific running", func(r *automationRules) { r.PauseRunning = "myapp.exe" }, ruleInputs{RunningMatch: true}, false},
		{"specific foreground", func(r *automationRules) { r.PauseRunning = "myapp.exe" }, ruleInputs{Foreground: "MYAPP.EXE"}, false},
		{"duplicate", func(r *automationRules) { r.SafeProject = true }, ruleInputs{Projection: true}, true},
		{"extra", func(r *automationRules) { r.SafeExtra = true; r.Baseline = 2 }, ruleInputs{Screens: 3}, true},
		{"meeting", func(r *automationRules) { r.SafeMeeting = true }, ruleInputs{Foreground: "WeMeetApp.exe"}, true},
		{"safe app", func(r *automationRules) { r.SafeForeground = "abc, ZOOM.EXE" }, ruleInputs{Foreground: "zoom"}, true},
		{"safe time", func(r *automationRules) { r.SafeWhen.Enabled = true }, ruleInputs{Now: ruleClock(18, 10, 0)}, true},
	}
	for _, tc := range tests {
		t.Run(tc.condition, func(t *testing.T) {
			r := defaultRules()
			tc.enable(&r)
			p := r.resolve(tc.match)
			if !p.Paused || p.Safe != tc.safe {
				t.Fatal(p)
			}
			if p = r.resolve(ruleInputs{Screens: 1}); p.Paused || p.Safe {
				t.Fatal("condition did not clear", p)
			}
		})
	}
	if appMatches("app, myApp", "APPHELPER.EXE") || !appMatches("app, my APP.EXE", filepath.Join(t.TempDir(), "My App.exe")) {
		t.Fatal("executable matching must be case-insensitive, exact, and space-safe")
	}
}

func TestAutomationPersistence(t *testing.T) {
	orig := autoEngine
	defer func() { autoEngine = orig }()
	dir := t.TempDir()
	if err := automationInit(dir); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(automationPoll(3), AutomationPlan{}) {
		t.Fatal("unexpected default")
	}
	file := filepath.Join(dir, "rules.json")
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("reading defaults should not write settings")
	}
	prefs := defaultRules()
	prefs.Mode = 2
	prefs.Scenes[0].Dirs = []string{t.TempDir(), t.TempDir()}
	if err := storeRules(file, prefs); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(file)
	if err != nil || automationValidate(saved) != nil {
		t.Fatal(err)
	}
	if err = automationInit(dir); err != nil {
		t.Fatal(err)
	}
	if got := automationPoll(2); got.Name != "工作" || !slices.Equal(got.Dirs, prefs.Scenes[0].Dirs) {
		t.Fatal(got)
	}
	for _, makeBad := range []func(*automationRules){
		func(p *automationRules) { p.Version = 23 },
		func(p *automationRules) { p.Mode = 8 },
		func(p *automationRules) { p.Scenes[0].Name = p.Scenes[1].Name },
		func(p *automationRules) { p.Scenes[0].Minutes = 1441 },
		func(p *automationRules) { p.Scenes[0].Brightness = 101 },
		func(p *automationRules) { p.Scenes[0].Dirs = []string{"relative"} },
		func(p *automationRules) { p.Scenes[0].When.Week = 0 },
		func(p *automationRules) { p.SafeWhen.Start = "8:30" },
		func(p *automationRules) { p.Baseline = 0 },
	} {
		bad := prefs
		makeBad(&bad)
		b, _ := json.Marshal(bad)
		if automationValidate(b) == nil || storeRules(file, bad) == nil {
			t.Fatalf("invalid config accepted: %s", b)
		}
	}
	if err = os.WriteFile(file, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if automationInit(dir) == nil || automationPoll(2).Name != "工作" {
		t.Fatal("bad import replaced active configuration")
	}
	if err = automationInit(t.TempDir()); err != nil || automationPoll(2).Name != "" {
		t.Fatal("new directory inherited old settings")
	}
}
