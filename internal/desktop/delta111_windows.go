package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"photo-rotator/internal/intent"
)

var errNoDelta111 = errors.New("与所选基线相比没有新增或更新，无需导出。删除不会同步。")

// Only additions and updates cross devices. Omission never means deletion.
func changedMap111[K comparable, V comparable](before, now map[K]V) map[K]V {
	var out map[K]V
	for k, v := range now {
		if old, ok := before[k]; !ok || v != old {
			if out == nil {
				out = map[K]V{}
			}
			out[k] = v
		}
	}
	return out
}

// Deliver the new total multiplicity of each changed record. The existing
// merge uses max multiplicity so receiving the same delta twice is safe.
func addedEvents111[T any, K comparable](before, now []T, key func(T) K) []T {
	count := map[K]int{}
	for _, e := range before {
		count[key(e)]--
	}
	for _, e := range now {
		count[key(e)]++
	}
	var out []T
	for _, e := range now {
		if count[key(e)] > 0 {
			out = append(out, e)
		}
	}
	return out
}

func changedRows111[T any, K comparable](before, now []T, key func(T) K) []T {
	byID := make(map[K]T, len(before))
	for _, r := range before {
		byID[key(r)] = r
	}
	var out []T
	for _, r := range now {
		if old, ok := byID[key(r)]; !ok || !reflect.DeepEqual(old, r) {
			out = append(out, r)
		}
	}
	return out
}

func profileMap111(f tasteFile) map[string]tasteFile {
	profiles := make(map[string]tasteFile, len(f.Profiles)+1)
	for name, p := range f.Profiles {
		profiles[name] = p
	}
	f.Profiles = nil
	profiles[profileName110(f)] = f
	return profiles
}

func changedProfile111(old, now tasteFile) tasteFile {
	byID := make(map[string]photoRating, len(old.Ratings))
	for _, r := range old.Ratings {
		byID[r.Digest] = r
	}
	now.Ratings = slices.DeleteFunc(now.Ratings, func(r photoRating) bool { return byID[r.Digest] == r })
	now.Reasons = changedMap111(old.Reasons, now.Reasons)
	now.TagBoost = changedMap111(old.TagBoost, now.TagBoost)
	now.Blocked = changedMap111(old.Blocked, now.Blocked)
	now.Removed = changedMap111(old.Removed, now.Removed)
	if now.Stable == old.Stable && now.Weights == old.Weights {
		now.Stable = false
		now.Weights = [8]int{}
	}
	// A training window and its predictions form one revision. Model
	// coefficients are indivisible, but per-image samples can travel alone.
	if reflect.DeepEqual(now.Six, old.Six) {
		now.Six = nil
	} else if now.Six != nil && old.Six != nil {
		now.Six.Samples = changedMap111(old.Six.Samples, now.Six.Samples)
		now.Six.Excluded = changedMap111(old.Six.Excluded, now.Six.Excluded)
	}
	now.Feedback = changedRows111(old.Feedback, now.Feedback, func(v tasteVote) string { return v.Digest })
	now.Trend = changedRows111(old.Trend, now.Trend, func(v tasteSnapshot) string { return v.Day })
	now.Audit.Days = changedRows111(old.Audit.Days, now.Audit.Days, func(v preferenceDay) string { return v.Day })
	now.Audit.Low = changedRows111(old.Audit.Low, now.Audit.Low, func(v auditLow) auditLow { return v })
	for i, records := range []*[]tasteAnswer{&now.Answers, &now.Portraits, &now.Daily} {
		if slices.Equal(*records, [][]tasteAnswer{old.Answers, old.Portraits, old.Daily}[i]) && slices.Equal(now.Predictions[i], old.Predictions[i]) {
			*records = nil
			now.Predictions[i] = nil
		}
	}
	if len(now.Daily) == 0 {
		now.Day = ""
		now.DailyStart = 0
	}
	return now
}

func tasteDelta111(base, current archivePayload) (map[string]json.RawMessage, bool, error) {
	var old, now tasteFile
	var ai0, ai aiSettings
	var cfg0, cfg dnaConfig
	var prev, next intent.Model
	for _, x := range []struct {
		name          string
		before, after any
	}{
		{"taste.json", &old, &now}, {"ai-settings.json", &ai0, &ai}, {"dna.json", &cfg0, &cfg}, {adaptiveFile, &prev, &next},
	} {
		if b := base.Files[x.name]; b != nil && json.Unmarshal(b, x.before) != nil {
			return nil, false, errOfflineBackup
		}
		if b := current.Files[x.name]; b != nil && json.Unmarshal(b, x.after) != nil {
			return nil, false, errOfflineBackup
		}
	}

	was := profileMap111(old)
	// Retain name/key pairs for affinity and model event key remapping.
	active := profileName110(now)
	var out tasteFile
	children := map[string]tasteFile{}
	changed := false
	for name, f := range profileMap111(now) {
		prior, exists := was[name]
		p := changedProfile111(prior, f)
		if !exists || !emptyTaste110(p) {
			changed = true
		}
		if name == active {
			out = p
		} else {
			children[name] = p
		}
	}
	out.Profiles = children
	ai.Affinity = changedMap111(ai0.Affinity, ai.Affinity)
	next.Events = addedEvents111(prev.Events, next.Events, func(e intent.Event) string {
		b, _ := json.Marshal(e)
		return string(b)
	})
	dna := cfg.Weights != cfg0.Weights
	if !dna {
		cfg.Weights = [8]int{}
	}
	if !changed && !dna && len(ai.Affinity) == 0 && len(next.Events) == 0 {
		return nil, false, nil
	}
	a, err := sealTaste(out, cfg.Weights, ai.Affinity)
	if err != nil {
		return nil, false, err
	}
	if len(next.Events) > 0 {
		if a.Payload.Files[adaptiveFile], err = json.Marshal(next); err != nil {
			return nil, false, err
		}
	}
	return a.Payload.Files, dna, nil
}

// Do not treat the defaults for absent settings as incoming changes.
func mergeDelta111(base string, part archivePayload, incoming bool, j *journey110) (map[string]json.RawMessage, int, error) {
	if j.Base111 != "" && incoming {
		var local, patch tasteFile
		if err := readBase110(base, "taste.json", &local); err != nil {
			return nil, 0, err
		}
		if json.Unmarshal(part.Files["taste.json"], &patch) != nil {
			return nil, 0, errOfflineBackup
		}
		profiles := profileMap111(local)
		preserve := func(p *tasteFile) {
			old := profiles[profileName110(*p)]
			if p.Weights == [8]int{} && !p.Stable {
				p.Weights, p.Stable = old.Weights, old.Stable
			}
		}
		preserve(&patch)
		for name, p := range patch.Profiles {
			preserve(&p)
			patch.Profiles[name] = p
		}
		raw, err := json.Marshal(patch)
		if err != nil {
			return nil, 0, err
		}
		// Preserve the decoded archive during preview.
		part.Files = maps.Clone(part.Files)
		part.Files["taste.json"] = raw
	}
	files, n, err := mergeTaste110(base, part, incoming)
	if j.Base111 != "" && !j.DNA111 {
		delete(files, "dna.json")
	}
	return files, n, err
}

func delta111(base, current archiveEnvelope) (archiveEnvelope, error) {
	var zero archiveEnvelope
	if !validJourney110(current.Payload) || current.Payload.Journey.Base111 != "" {
		return zero, errOfflineBackup
	}
	now := current.Payload.Journey
	if base.Payload.Journey != nil && base.Payload.Journey.Base111 != "" {
		return zero, errors.New("基线必须是完整的随身摄影档案，不能使用增量包。")
	}
	selected, err := chooseJourney110(base, shareAll110, 0)
	if err != nil {
		return zero, err
	}
	old := selected.Payload.Journey
	if now.Scope&^old.Scope != 0 {
		return zero, errors.New("基线不含部分勾选项，请取消这些勾选或先导出新的完整档案。\r\n基线内容\r\n" + preview110(selected.Payload))
	}
	j := &journey110{Base111: base.Digest}
	data := archivePayload{Version: portable110, Journey: j}
	if now.Scope&shareTaste110 != 0 {
		data.Files, j.DNA111, err = tasteDelta111(selected.Payload, current.Payload)
		if err != nil {
			return zero, err
		}
		if len(data.Files) > 0 {
			j.Scope |= shareTaste110
		}
	}
	if now.Scope&shareRules110 != 0 && (now.Gate != old.Gate || now.Rotation != old.Rotation) {
		j.Scope |= shareRules110
		j.Gate, j.Rotation = now.Gate, now.Rotation
	}
	if now.Scope&shareEvents110 != 0 {
		j.Events = addedEvents111(old.Events, now.Events, func(e event105) event105 { return e })
		if len(j.Events) > 0 {
			j.Scope |= shareEvents110
		}
	}
	if now.Scope&shareNotes110 != 0 {
		j.Lessons = changedMap111(old.Lessons, now.Lessons)
		if len(j.Lessons) > 0 {
			j.Scope |= shareNotes110
		}
	}
	if now.Scope&shareMarks110 != 0 {
		j.Marks = changedMap111(old.Marks, now.Marks)
		if len(j.Marks) > 0 {
			j.Scope |= shareMarks110
		}
	}
	if now.Scope&shareGear110 != 0 {
		for _, k := range now.Gear.Kits {
			if !slices.Contains(old.Gear.Kits, k) {
				j.Gear.Kits = append(j.Gear.Kits, k)
			}
		}
		if len(j.Gear.Kits) > 0 {
			j.Scope |= shareGear110
		}
	}
	if j.Scope == 0 {
		return zero, errNoDelta111
	}
	j.Prints = now.Prints
	j.Prints = selectedPrints111(data)
	return archiveSeal(data)
}

func checkDeltaPath111(src, dest string) error {
	st, err := os.Stat(src)
	if err != nil {
		return err
	}
	next, e := os.Stat(dest)
	if e != nil && !os.IsNotExist(e) {
		return e
	}
	if strings.EqualFold(filepath.Clean(src), filepath.Clean(dest)) || e == nil && os.SameFile(st, next) {
		return errors.New("增量包不能覆盖基线文件，请换一个文件名。")
	}
	return nil
}

func (u *journeyUI110) exportDelta111(scope uint, pass []byte) error {
	if !albumConfirm(u.h, "请选择双方已经使用的完整随身摄影档案作为基线。\r\n\r\n请使用基线密码。将另存相对基线的新增和更新，不同步删除。请勿选择定期覆盖的文件作为长期基线。") || !u.active() {
		return nil
	}
	path, err := chooseLocalFile(u.h, "restore", "")
	if err != nil || path == "" || !u.active() {
		return err
	}
	base, err := importOffline(path, pass)
	if err != nil {
		return err
	}
	full, omitted, err := collectJourney110(scope)
	if err != nil {
		return err
	}
	delta, err := delta111(base, full)
	if err != nil {
		return err
	}
	prompt := fmt.Sprintf("相对基线 %.12s 的累计增量\r\n\r\n%s\r\n\r\n跳过未索引或受保护项目 %d 条。请另存为新文件，在其他电脑使用「导入与预览」合并。", base.Digest, preview110(delta.Payload), omitted)
	if !albumConfirm(u.h, prompt) || !u.active() {
		return nil
	}
	dest, err := chooseLocalFile(u.h, "backup", filepath.Dir(path))
	if err != nil || dest == "" || !u.active() {
		return err
	}
	if err = checkDeltaPath111(path, dest); err != nil {
		return err
	}
	if err = exportOffline(dest, pass, delta); err != nil {
		return err
	}
	setText(u.status, "已导出加密增量 · "+dest)
	return nil
}
