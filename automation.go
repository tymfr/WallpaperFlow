package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The effective scene is a transient overlay. The user's normal configuration
// and their manual pause state never change when a rule begins or ends.
type AutomationPlan struct {
	Name                                  string
	Dirs                                  []string
	Minutes                               int
	Paused, Safe, Mirror, Favorites, Fade bool
	Brightness                            int
}

type ruleTime struct {
	Enabled    bool
	Week       uint8 // Bit zero is Monday. Overnight intervals belong to their start day.
	Start, End string
}
type sceneRule struct {
	AutomationPlan
	When       ruleTime
	Foreground string
}
type automationRules struct {
	Version                                                    int
	Mode                                                       int // 0 follows the main configuration, 1 is automatic, 2..7 are manual.
	Scenes                                                     [6]sceneRule
	PauseFull, PauseVideo, PausePPT, PauseRemote, PauseBattery bool
	PauseRunning                                               string
	SafeProject, SafeExtra, SafeMeeting                        bool
	Baseline                                                   int
	SafeForeground                                             string
	SafeWhen                                                   ruleTime
}
type ruleInputs struct {
	Now                                                         time.Time
	Foreground                                                  string
	Screens                                                     int
	Full, Remote, Battery, Projection, Presenting, RunningMatch bool
}

func defaultRules() automationRules {
	return automationRules{
		Version: 1, Baseline: 1,
		Scenes: [6]sceneRule{
			{AutomationPlan: AutomationPlan{Name: "工作", Minutes: 30}, When: ruleTime{true, 31, "09:00", "18:00"}},
			{AutomationPlan: AutomationPlan{Name: "日常", Minutes: 5}, When: ruleTime{false, 127, "08:00", "22:00"}},
			{AutomationPlan: AutomationPlan{Name: "欣赏", Minutes: 1, Favorites: true, Fade: true}, When: ruleTime{false, 127, "19:00", "21:00"}},
			{AutomationPlan: AutomationPlan{Name: "夜间", Minutes: 15, Brightness: 55}, When: ruleTime{true, 127, "22:00", "07:00"}},
			{AutomationPlan: AutomationPlan{Name: "会议", Paused: true, Safe: true, Mirror: true}, When: ruleTime{false, 31, "10:00", "11:00"}},
			{AutomationPlan: AutomationPlan{Name: "游戏", Paused: true}, When: ruleTime{false, 127, "20:00", "22:00"}},
		},
		SafeWhen: ruleTime{false, 31, "09:00", "18:00"},
	}
}

func parseRuleTime(s string) int {
	if len(s) != 5 || s[2] != ':' {
		return -1
	}
	for _, i := range []int{0, 1, 3, 4} {
		if s[i] < '0' || s[i] > '9' {
			return -1
		}
	}
	h, m := int(s[0]-'0')*10+int(s[1]-'0'), int(s[3]-'0')*10+int(s[4]-'0')
	if h > 23 || m > 59 {
		return -1
	}
	return 60*h + m
}
func (t ruleTime) valid() error {
	if parseRuleTime(t.Start) < 0 || parseRuleTime(t.End) < 0 {
		return errors.New("时间请填 00:00 到 23:59，例如 09:30")
	}
	if t.Week > 127 || t.Enabled && t.Week == 0 {
		return errors.New("请至少选择一天")
	}
	return nil
}
func (t ruleTime) matches(now time.Time) bool {
	if !t.Enabled {
		return false
	}
	start, end := parseRuleTime(t.Start), parseRuleTime(t.End)
	if start < 0 || end < 0 {
		return false
	}
	n := now.Hour()*60 + now.Minute()
	day := (int(now.Weekday()) + 6) % 7
	if start < end && (n < start || n >= end) {
		return false
	}
	if start > end {
		if n < end {
			day = (day + 6) % 7
		} else if n < start {
			return false
		}
	}
	return t.Week&(1<<day) != 0
}

func (s sceneRule) valid() error {
	if s.Minutes < 0 || s.Minutes > 1440 {
		return errors.New("换图间隔请填 0 到 1440 分钟")
	}
	if s.Brightness < 0 || s.Brightness > 100 {
		return errors.New("亮度请填 0 到 100")
	}
	for _, dir := range s.Dirs {
		if !filepath.IsAbs(dir) || strings.ContainsRune(dir, 0) {
			return errors.New("请填写文件夹的完整路径")
		}
	}
	if strings.TrimSpace(s.Name) == "" || strings.ContainsRune(s.Name, 0) || len([]rune(s.Name)) > 16 {
		return errors.New("场景名称应为 1 到 16 个字")
	}
	if strings.ContainsRune(s.Foreground, 0) {
		return errors.New("程序名称无效")
	}
	return s.When.valid()
}
func (r automationRules) valid() error {
	if r.Version != 1 || r.Mode < 0 || r.Mode > len(r.Scenes)+1 {
		return errors.New("场景版本或运行模式无效")
	}
	if r.Baseline < 1 || r.Baseline > 64 {
		return errors.New("常用屏幕数请填 1 到 64")
	}
	if strings.ContainsRune(r.PauseRunning+r.SafeForeground, 0) {
		return errors.New("程序名称无效")
	}
	if err := r.SafeWhen.valid(); err != nil {
		return fmt.Errorf("隐私时段：%w", err)
	}
	seen := map[string]bool{}
	for _, s := range r.Scenes {
		if err := s.valid(); err != nil {
			return fmt.Errorf("场景 %s：%w", s.Name, err)
		}
		if seen[s.Name] {
			return fmt.Errorf("场景名称“%s”重复", s.Name)
		}
		seen[s.Name] = true
	}
	return nil
}

func appName(text string) string {
	text = strings.Trim(strings.TrimSpace(text), "\"")
	if text == "" {
		return ""
	}
	return strings.TrimSuffix(strings.ToLower(filepath.Base(text)), ".exe")
}
func automationApps(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune("、,;，；\r\n", r) })
}
func appMatches(apps, foreground string) bool {
	name := appName(foreground)
	if name == "" || apps == "" {
		return false
	}
	for _, candidate := range automationApps(apps) {
		if name == appName(candidate) {
			return true
		}
	}
	return false
}

const (
	presentationApps = "powerpnt,wpp,soffice.bin,impress"
	mediaApps        = "vlc,potplayermini,potplayermini64,mpv,wmplayer,mpc-hc,mpc-hc64,mpc-be,mpc-be64,video.ui,microsoft.media.player,mediaplayer"
	meetingApps      = "teams,ms-teams,zoom,wemeetapp,tencentmeeting,webex,atmgr,voovmeeting"
)

func (r automationRules) resolve(in ruleInputs) AutomationPlan {
	var p AutomationPlan
	switch r.Mode {
	case 0:
	case 1:
		// Foreground matches beat schedules. Ties use the order in the scene picker.
		for _, s := range r.Scenes {
			if appMatches(s.Foreground, in.Foreground) {
				p = s.AutomationPlan
				break
			}
			if p.Name == "" && s.When.matches(in.Now) {
				p = s.AutomationPlan
			}
		}
	default:
		if r.Mode <= len(r.Scenes)+1 && r.Mode >= 2 {
			p = r.Scenes[r.Mode-2].AutomationPlan
		}
	}
	p.Safe = p.Safe || r.SafeWhen.matches(in.Now) ||
		r.SafeProject && in.Projection || r.SafeExtra && in.Screens > r.Baseline ||
		r.SafeMeeting && appMatches(meetingApps, in.Foreground) || appMatches(r.SafeForeground, in.Foreground)
	p.Paused = p.Paused || p.Safe || r.PauseFull && in.Full ||
		r.PausePPT && (in.Presenting || in.Full && appMatches(presentationApps, in.Foreground)) ||
		r.PauseVideo && in.Full && appMatches(mediaApps, in.Foreground) ||
		r.PauseRemote && in.Remote || r.PauseBattery && in.Battery ||
		r.PauseRunning != "" && (in.RunningMatch || appMatches(r.PauseRunning, in.Foreground))
	p.Dirs = slices.Clone(p.Dirs)
	return p
}

func decodeRules(data []byte) (automationRules, error) {
	var r automationRules
	if err := json.Unmarshal(data, &r); err != nil {
		return r, err
	}
	return r, r.valid()
}
func automationValidate(data []byte) error { _, err := decodeRules(data); return err }

func storeRules(path string, r automationRules) error {
	if err := r.valid(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "rules-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(r)
	if err == nil {
		err = file.Sync()
	}
	ce := file.Close()
	if err != nil {
		return err
	}
	if ce != nil {
		return ce
	}
	return os.Rename(file.Name(), path)
}
