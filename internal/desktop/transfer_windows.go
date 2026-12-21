package desktop

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
)

const portableTaste = 2

// A profile-only archive never carries source directories, execution flags,
// credentials, face contours or permission to enable analysis on another PC.
func sealTaste(f tasteFile, weights [8]int, affinity map[string]int) (archiveEnvelope, error) {
	raw, e := json.Marshal(f)
	if e != nil {
		return archiveEnvelope{}, e
	}
	ai, e := json.Marshal(aiSettings{Affinity: affinity})
	if e != nil {
		return archiveEnvelope{}, e
	}
	dna, e := json.Marshal(dnaConfig{Weights: weights})
	if e != nil {
		return archiveEnvelope{}, e
	}
	return archiveSeal(archivePayload{Version: portableTaste, Files: map[string]json.RawMessage{
		"taste.json": raw, "ai-settings.json": ai, "dna.json": dna,
	}})
}

func collectTaste() (archiveEnvelope, error) {
	aiService.Lock()
	affinity := maps.Clone(aiService.conf.Affinity)
	aiService.Unlock()
	dna.RLock()
	weights := dna.cfg.Weights
	dna.RUnlock()
	a, err := sealTaste(tasteCurrent(), weights, affinity)
	if err != nil {
		return archiveEnvelope{}, err
	}
	return adaptiveExport(a)
}
func validTransfer(f tasteFile) bool {
	if !taste5Valid(f) || len([]rune(f.Profile)) > 18 || strings.ContainsAny(f.Profile, "\x00\r\n\t") {
		return false
	}
	for _, p := range f.Profiles {
		if !validTransfer(p) {
			return false
		}
	}
	for _, r := range f.Ratings {
		if r.Digest == "" || r.Score < 0 || r.Score > 100 || r.Original < 0 || r.Original > 100 {
			return false
		}
	}
	for _, w := range f.Weights {
		if w < -3 || w > 3 {
			return false
		}
	}
	for _, w := range f.TagBoost {
		if w < -10 || w > 10 {
			return false
		}
	}
	for _, x := range [][]tasteAnswer{f.Portraits, f.Answers, f.Daily} {
		for _, a := range x {
			if a.Focus < 0 || a.Focus >= focusCount || a.Choice < 1 || a.Choice > 5 {
				return false
			}
		}
	}
	return true
}
func validTastePayload(d archivePayload) bool {
	if d.Version != portableTaste || len(d.Notes) != 0 || (len(d.Files) != 3 && !(len(d.Files) == 4 && validIntelligence(d.Files[adaptiveFile]))) {
		return false
	}
	var f tasteFile
	var ai aiSettings
	var cfg dnaConfig
	if json.Unmarshal(d.Files["taste.json"], &f) != nil || !validTransfer(f) || json.Unmarshal(d.Files["ai-settings.json"], &ai) != nil || json.Unmarshal(d.Files["dna.json"], &cfg) != nil || cfg.Enabled {
		return false
	}
	for _, v := range ai.Affinity {
		if v < -50 || v > 50 {
			return false
		}
	}
	return true
}

// Merge only preferences into this machine's policy at startup, even when
// a password-protected file was created elsewhere. Settings never cross over.
func matchingTasteFiles(base string, d archivePayload) (map[string]json.RawMessage, error) {
	if !validTastePayload(d) {
		return nil, errOfflineBackup
	}
	var f tasteFile
	var ai, local aiSettings
	var cfg, machine dnaConfig
	read := func(name string, src, dst any) error {
		if e := json.Unmarshal(d.Files[name], src); e != nil {
			return e
		}
		b, e := privacyReadFile(filepath.Join(base, name))
		if os.IsNotExist(e) {
			return nil
		}
		if e != nil {
			return e
		}
		return json.Unmarshal(b, dst)
	}
	local.Economy, local.Fullscreen, local.Battery = true, true, true
	if e := read("ai-settings.json", &ai, &local); e != nil {
		return nil, e
	}
	if e := read("dna.json", &cfg, &machine); e != nil {
		return nil, e
	}
	if e := json.Unmarshal(d.Files["taste.json"], &f); e != nil {
		return nil, e
	}
	local.Affinity = ai.Affinity
	local.Revision++
	machine.Weights = cfg.Weights
	files := map[string]json.RawMessage{}
	for name, v := range map[string]any{"taste.json": f, "ai-settings.json": local, "dna.json": machine} {
		raw, e := json.Marshal(v)
		if e != nil {
			return nil, e
		}
		files[name] = raw
	}
	if d.Files[adaptiveFile] != nil {
		raw, err := adaptiveImport(base, d)
		if err != nil {
			return nil, err
		}
		files[adaptiveFile] = raw
	}
	return files, nil
}
func init() {
	english["仅迁移审美"] = "Taste only"
	english["仅包含审美档案、评分与训练。不会覆盖新电脑的目录、收藏或权限。"] = "Profiles, ratings and training only. Keep local folders, favorites and permissions."
	english["仅替换所有审美档案、评分和偏好？恢复前会备份，重启后生效。"] = "Replace all profiles, ratings and taste preferences after backup? Restarts are required."
	english["所选文件是完整备份，请取消仅迁移审美后再恢复。"] = "This is a full backup. Uncheck Taste only to restore it."
}
