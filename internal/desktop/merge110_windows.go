package desktop

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"photo-rotator/internal/intent"
)

// mergeTaste110 runs both in the preview and at next startup. Read the
// destination afresh, without touching live models or writing any files.
func mergeTaste110(base string, d archivePayload, preferIncoming bool) (map[string]json.RawMessage, int, error) {
	files, err := matchingTasteFiles(base, d)
	if err != nil {
		return nil, 0, err
	}
	read := func(name string, into any) error {
		b, e := privacyReadFile(filepath.Join(base, name))
		if os.IsNotExist(e) {
			return nil
		}
		if e != nil {
			return e
		}
		if !archiveValid(name, b) || json.Unmarshal(b, into) != nil {
			return errOfflineBackup
		}
		return nil
	}
	var src, local tasteFile
	if err = read("taste.json", &local); err != nil {
		return nil, 0, err
	}
	if json.Unmarshal(files["taste.json"], &src) != nil || !validTransfer(local) {
		return nil, 0, errOfflineBackup
	}
	merged, keys, n, err := mergeProfiles110(local, src, preferIncoming)
	if err != nil {
		return nil, 0, err
	}

	// matchingTasteFiles keeps local privacy, performance and analysis flags.
	var ai, prior aiSettings
	if err = read("ai-settings.json", &prior); err != nil {
		return nil, 0, err
	}
	if json.Unmarshal(files["ai-settings.json"], &ai) != nil {
		return nil, 0, errOfflineBackup
	}
	incoming := map[string]int{}
	for key, v := range ai.Affinity {
		if strings.HasPrefix(key, "\x00") {
			old, tag, ok := strings.Cut(key[1:], "\x00")
			if !ok || old == "" {
				return nil, 0, errOfflineBackup
			}
			if k, found := keys[old]; found {
				key = taste5Prefix(tasteFile{ProfileKey: k}) + tag
			}
		}
		incoming[key] = v
	}
	if preferIncoming {
		ai.Affinity = unionMap110(incoming, prior.Affinity)
	} else {
		ai.Affinity = unionMap110(prior.Affinity, incoming)
	}
	if maps.Equal(ai.Affinity, prior.Affinity) {
		ai.Revision = prior.Revision
	}
	var cfg, machine dnaConfig
	if err = read("dna.json", &machine); err != nil {
		return nil, 0, err
	}
	if json.Unmarshal(files["dna.json"], &cfg) != nil {
		return nil, 0, errOfflineBackup
	}
	if !preferIncoming && machine.Weights != [8]int{} {
		cfg.Weights = machine.Weights
	}

	if data := files[adaptiveFile]; data != nil {
		var old, in intent.Model
		if err = read(adaptiveFile, &old); err != nil {
			return nil, 0, err
		}
		if json.Unmarshal(data, &in) != nil {
			return nil, 0, errOfflineBackup
		}
		for i, e := range in.Events {
			if k, ok := keys[e.Profile]; ok {
				in.Events[i].Profile = k
			}
		}
		if preferIncoming {
			in.Events = eventUnion110(in.Events, old.Events)
		} else {
			in.Events = eventUnion110(old.Events, in.Events)
		}
		if !in.Valid() {
			return nil, 0, errOfflineBackup
		}
		if files[adaptiveFile], err = json.Marshal(in); err != nil {
			return nil, 0, err
		}
	}
	for name, value := range map[string]any{"taste.json": merged, "ai-settings.json": ai, "dna.json": cfg} {
		b, e := json.Marshal(value)
		if e != nil || !archiveValid(name, b) {
			return nil, 0, errOfflineBackup
		}
		files[name] = b
	}
	return files, n, nil
}

func profileName110(f tasteFile) string {
	if f.Profile == "" {
		return taste5Default
	}
	return f.Profile
}

// Only the active profile owns the directory. Profile names are portable;
// the opaque key for a matching profile must remain the destination key.
func mergeProfiles110(local, src tasteFile, preferIncoming bool) (tasteFile, map[string]string, int, error) {
	profiles := make(map[string]tasteFile)
	keys := make(map[string]string)
	owners := make(map[string]string)
	active := profileName110(local)
	conflicts := 0
	add := func(f tasteFile, incoming bool) error {
		name := profileName110(f)
		f.Profiles = nil
		if len(f.Answers) > tasteRounds || len(f.Portraits) > tasteRounds || len(f.Daily) > 40 || len(f.Feedback) > 96 {
			return errOfflineBackup
		}
		seen := make(map[string]bool, len(f.Ratings))
		for _, r := range f.Ratings {
			if seen[r.Digest] {
				return errOfflineBackup
			}
			seen[r.Digest] = true
		}
		old, exists := profiles[name]
		key := f.ProfileKey
		if incoming && exists && !reflect.DeepEqual(old, f) {
			var n int
			f, n = profileUnion110(old, f, preferIncoming)
			conflicts += n
			f.ProfileKey = old.ProfileKey
		}
		if incoming {
			if k, ok := keys[key]; ok && k != f.ProfileKey {
				return errOfflineBackup
			}
			keys[key] = f.ProfileKey
		}
		if f.ProfileKey != "" {
			if prev, ok := owners[f.ProfileKey]; ok && prev != name {
				return errors.New("两台电脑的档案标识对应不同名称，请先核对档案。")
			}
			owners[f.ProfileKey] = name
		}
		profiles[name] = f
		return nil
	}
	// A fresh installation must inherit the active profile from the source.
	if local.Profile == "" && local.ProfileKey == "" && len(local.Profiles) == 0 && emptyTaste110(local) {
		active = profileName110(src)
	} else {
		if err := add(local, false); err != nil {
			return tasteFile{}, nil, 0, err
		}
		for _, p := range local.Profiles {
			if err := add(p, false); err != nil {
				return tasteFile{}, nil, 0, err
			}
		}
	}
	if err := add(src, true); err != nil {
		return tasteFile{}, nil, 0, err
	}
	for _, p := range src.Profiles {
		if err := add(p, true); err != nil {
			return tasteFile{}, nil, 0, err
		}
	}
	if len(profiles) > 8 {
		return tasteFile{}, nil, 0, errors.New("合并后会超过 8 套审美档案，请先整理同名档案。")
	}
	out := profiles[active]
	delete(profiles, active)
	if len(profiles) > 0 {
		out.Profile = active
		for k, p := range profiles {
			p.Profile = k
			profiles[k] = p
		}
		out.Profiles = profiles
	}
	if !validTransfer(out) {
		return tasteFile{}, nil, 0, errOfflineBackup
	}
	return out, keys, conflicts, nil
}

func emptyTaste110(f tasteFile) bool {
	return f.Six == nil && !f.Stable && f.Weights == [8]int{} && len(f.Ratings)+len(f.Answers)+len(f.Portraits)+len(f.Daily)+len(f.Reasons)+len(f.Audit.Days)+len(f.Audit.Low)+len(f.Trend)+len(f.Feedback)+len(f.Blocked)+len(f.Removed)+len(f.TagBoost) == 0
}

func unionMap110[V any](preferred, other map[string]V) map[string]V {
	if len(other) == 0 {
		return maps.Clone(preferred)
	}
	out := maps.Clone(other)
	maps.Copy(out, preferred)
	return out
}

// Keep newest entries last, matching the training windows and undo code.
// The preferred list gets the last word and first claim on limited space.
func unionRecords110[T any, K comparable](preferred, other []T, limit int, key func(T) K) []T {
	seen := make(map[K]bool, len(preferred)+len(other))
	var out []T
	for _, list := range [][]T{preferred, other} {
		for i := len(list) - 1; i >= 0; i-- {
			k := key(list[i])
			if !seen[k] && (limit == 0 || len(out) < limit) {
				seen[k] = true
				out = append(out, list[i])
			}
		}
	}
	slices.Reverse(out)
	return out
}

func profileUnion110(local, src tasteFile, preferIncoming bool) (tasteFile, int) {
	a, b := local, src
	if preferIncoming {
		a, b = b, a
	}
	scores := make(map[string]int, len(a.Ratings))
	for _, r := range a.Ratings {
		scores[r.Digest] = r.Score
	}
	conflicts := 0
	for _, r := range b.Ratings {
		if n, ok := scores[r.Digest]; ok && n != r.Score {
			conflicts++
		}
	}
	a.Ratings = unionRecords110(a.Ratings, b.Ratings, 0, func(r photoRating) string { return r.Digest })
	a.Reasons = unionMap110(a.Reasons, b.Reasons)
	a.TagBoost = unionMap110(a.TagBoost, b.TagBoost)
	if a.Weights == [8]int{} {
		a.Weights = b.Weights
	}
	a.Blocked = unionMap110(a.Blocked, b.Blocked)
	a.Removed = unionMap110(a.Removed, b.Removed)
	a.Feedback = unionRecords110(a.Feedback, b.Feedback, 96, func(v tasteVote) string { return v.Digest })
	a.Trend = unionRecords110(a.Trend, b.Trend, 0, func(v tasteSnapshot) string { return v.Day })
	slices.SortFunc(a.Trend, func(x, y tasteSnapshot) int { return strings.Compare(x.Day, y.Day) })
	a.Audit.Days = unionRecords110(a.Audit.Days, b.Audit.Days, 0, func(v preferenceDay) string { return v.Day })
	slices.SortFunc(a.Audit.Days, func(x, y preferenceDay) int { return strings.Compare(x.Day, y.Day) })
	a.Audit.Low = unionRecords110(a.Audit.Low, b.Audit.Low, 0, func(v auditLow) auditLow { return v })

	for mode, pairs := range []*[]tasteAnswer{&a.Answers, &a.Portraits, &a.Daily} {
		alt := [][]tasteAnswer{b.Answers, b.Portraits, b.Daily}[mode]
		if len(alt) == 0 {
			continue
		}
		// Preserve the link between each training choice and its prediction.
		type entry struct {
			answer tasteAnswer
			pred   int
			today  bool
		}
		entries := func(f tasteFile, items []tasteAnswer) []entry {
			rows := make([]entry, len(items))
			for i, item := range items {
				rows[i].answer = item
				rows[i].today = mode == 2 && i >= f.DailyStart && f.Day == max(a.Day, b.Day)
				if i < len(f.Predictions[mode]) {
					rows[i].pred = f.Predictions[mode][i]
				}
			}
			return rows
		}
		limit := tasteRounds
		if mode == 2 {
			limit = 40
		}
		rows := unionRecords110(entries(a, *pairs), entries(b, alt), limit, func(e entry) tasteAnswer {
			p := e.answer
			p.Choice = 0
			if p.Left > p.Right {
				p.Left, p.Right = p.Right, p.Left
			}
			return p
		})
		if mode == 2 {
			a.Day = max(a.Day, b.Day)
			slices.SortStableFunc(rows, func(x, y entry) int {
				if x.today == y.today {
					return 0
				}
				if x.today {
					return 1
				}
				return -1
			})
			a.DailyStart = len(rows)
		}
		*pairs = nil
		a.Predictions[mode] = nil
		for i, e := range rows {
			*pairs = append(*pairs, e.answer)
			a.Predictions[mode] = append(a.Predictions[mode], e.pred)
			if e.today {
				a.DailyStart = min(a.DailyStart, i)
			}
		}
	}

	if a.Six == nil {
		a.Six = b.Six
	} else if b.Six != nil {
		// Model coefficients are indivisible snapshots. Keep the chosen model,
		// merge the training set, and keep the other model as a fallback when free.
		six, alt := *a.Six, *b.Six
		if six.Current == nil {
			six.Current = alt.Current
		} else if six.Previous == nil && !reflect.DeepEqual(six.Current, alt.Current) {
			six.Previous = alt.Current
		}
		if !six.Configured && alt.Configured {
			six.Configured = true
			six.Weights = alt.Weights
		}
		six.Samples = unionMap110(six.Samples, alt.Samples)
		six.Excluded = unionMap110(six.Excluded, alt.Excluded)
		for d := range six.Excluded {
			if _, ok := a.Six.Samples[d]; ok {
				delete(six.Excluded, d)
			} else {
				delete(six.Samples, d)
			}
		}
		if six.Day < alt.Day {
			six.Day = alt.Day
			six.Done = alt.Done
		} else if six.Day == alt.Day {
			six.Done = unionRecords110(six.Done, alt.Done, 0, func(s string) string { return s })
		}
		a.Six = &six
	}
	return a, conflicts
}

// An event lacks a globally unique ID. Two real views of the same theme on
// one day must not collapse to one view. Use the larger multiplicity for
// each identical event to avoid inflating scores on a repeat import.
func eventUnion110(preferred, other []intent.Event) []intent.Event {
	type key struct {
		profile, features string
		day               int64
		kind              int
	}
	id := func(e intent.Event) key { return key{e.Profile, strings.Join(e.Features, "\x00"), e.Day, e.Kind} }
	counts := map[key]int{}
	for _, e := range preferred {
		counts[id(e)]++
	}
	var out []intent.Event
	for _, e := range other {
		k := id(e)
		if counts[k] > 0 {
			counts[k]--
			continue
		}
		out = append(out, e)
	}
	out = append(out, preferred...)
	return out[max(0, len(out)-intent.MaxSamples):]
}
