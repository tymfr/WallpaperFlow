package desktop

import (
	"encoding/json"
	"path/filepath"
	"photo-rotator/internal/spaces"
)

const spaceFile = "desktop-spaces.json"

var spaceSettings spaces.Settings
var spaceMood int

func validateSpaces(b []byte) bool {
	var s spaces.Settings
	return json.Unmarshal(b, &s) == nil && s.Valid()
}
func loadSpaces(base string) {
	spaceSettings = spaces.Settings{}
	spaceMood = 0
	if raw, e := privacyReadFile(filepath.Join(base, spaceFile)); e == nil && validateSpaces(raw) {
		_ = json.Unmarshal(raw, &spaceSettings)
	}
}
func applySpace(result *sceneResult, f ruleInputs, id string) {
	profile := spaceSettings.For(id)
	mood := profile.Resolve(f.Now, f.Battery)
	if result.plan.Safe || result.plan.Paused || prefs.Safety || vaultLocked() {
		mood = 0
	}
	if mood != spaceMood || sceneRuntime.desktop != id && mood != 0 {
		spaceMood = mood
		if wall != nil {
			wall.clearPending()
			wall.deck = nil
			sceneOrder(wall.queue)
		}
	}
	if mood == 0 {
		return
	}
	result.plan.Name = tr(spaceNames[mood])
	if profile.Minutes > 0 {
		result.plan.Minutes = profile.Minutes
	}
	if mood == spaces.AfterDark && (result.plan.Brightness == 0 || result.plan.Brightness > 62) {
		result.plan.Brightness = 62
	}
}
func spaceRank(m int, r *catalogRow) int {
	switch m {
	case spaces.Showcase:
		score := r.Quality
		if r.AI != nil && r.AI.Version == aiVersion {
			score = (r.AI.Technical + r.AI.Aesthetic + r.AI.Composition) / 3
		}
		score = personalizedScore(r.Digest, score)
		if score >= 90 {
			return 0
		}
		if score >= 75 {
			return 1
		}
	case spaces.Quiet:
		return sceneRank(sceneWork, r)
	case spaces.Fresh:
		return sceneRank(sceneNoon, r)
	case spaces.AfterDark:
		return sceneRank(sceneNight, r)
	case spaces.Discover:
		return sceneRank(sceneWeekend, r)
	case spaces.Warm:
		if sceneHas(r, "夕阳", "暖色", "日落", "金色", "秋天", "橙色", "温暖") {
			return 0
		}
		if r.Brightness >= .42 && r.Brightness <= .8 {
			return 1
		}
	}
	return 2
}

var spaceNames = []string{"沿用原有规则", "随时间变化", "专注留白", "清新自然", "暖色时光", "静谧夜景", "探索新图", "作品精选"}

func closeV4Windows() {
	closeSalon()
	clearVisits()
	closeIntelligence()
	closeWallLab()
	closeCraft()
	closeTastePortrait()
	closeAssetCenter()
	if h := spaceWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func init() {
	for zh, en := range map[string]string{
		"桌面空间": "Spaces", "私人审美": "My taste", "离线图库与 NAS": "Offline & NAS", "影像资产": "Assets", "我也想拍": "Recreate this", "产品维护": "Maintenance", "随时间变化": "Time of day", "专注留白": "Focus", "清新自然": "Nature", "暖色时光": "Warm light", "静谧夜景": "Night", "探索新图": "Explore", "全局默认": "All desktops", "当前虚拟桌面": "This desktop", "跟随全局": "Use default", "清晨": "Morning", "入夜": "Evening", "轮换间隔（分钟，0 沿用）": "Interval (min, 0 inherits)", "电池供电时优先专注留白": "Prioritize focus on battery", "应用空间": "Apply", "画面偏好": "Mood", "桌面范围": "Scope", "离线索引": "Offline index", "重新定位": "Relink", "导入 NAS": "Import NAS", "停止导入": "Stop", "产品维护与帮助": "Maintenance & help", "导出诊断": "Diagnostics", "备份与恢复": "Backups", "在线更新": "Updates", "保存索引快照": "Snapshot", "恢复索引": "Restore index", "使用指南": "Guide", "名称或标签": "Name or tag", "设备建议": "Devices", "开机和隐私设置保持不变。": "Startup and privacy remain unchanged.",
	} {
		english[zh] = en
	}
}
