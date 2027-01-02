package desktop

import "slices"

// A navigation change is neither Apply nor Cancel. Keep transient field values
// only for this visit to Settings. Never retain handles to destroyed controls.
func settingsDraft(page uintptr) func() {
	switch page {
	case idAdvanced:
		keys, protect := selectedKeys()
		return func() { loadKeyChoices(keys); advanced.extra[5].selectKey(protect); explainChoices() }
	case idDisplaySettings:
		captureDisplayDraft()
		drafts := slices.Clone(displayDrafts)
		mode, device := selected(hub.mode), selected(hub.device)
		return func() {
			for i, d := range displayDrafts {
				for j, prior := range drafts {
					if d.id == prior.id {
						displayDrafts[i].minutes, displayDrafts[i].folder = prior.minutes, prior.folder
						if j == device {
							setSelection(hub.device, i)
						}
						break
					}
				}
			}
			editingScreen = -1
			setSelection(hub.mode, mode)
			loadDisplayHub()
		}
	case idWelcome:
		dirs := slices.Clone(wizard.dirs)
		second, more, dirty, index := wizard.second, wizard.more, wizard.dirty, selected(hub.folder)
		restore := settingsFields(page)
		return func() {
			restore()
			wizard.dirs, wizard.second, wizard.more, wizard.dirty = dirs, second, more, dirty
			welcomeScan(index)
		}
	case idOptions:
		safe := opts.safeImage
		restore := settingsFields(page)
		return func() { restore(); opts.safeImage = safe; showSafeChoice() }
	case idRotationHub:
		restore := settingsFields(page)
		return func() { restore(); rotationRatioState() }
	case idAppearance, hubDaylight:
		return settingsFields(page)
	}
	return nil
}

func settingsInputs(page uintptr) (combos, edits, checks []uintptr) {
	switch page {
	case idOptions:
		return []uintptr{opts.fit, opts.theme, opts.size, opts.opacity}, []uintptr{opts.brightness}, []uintptr{opts.favorites, opts.smart, opts.adapt, opts.fade}
	case idAppearance:
		return []uintptr{hub.theme, hub.language, hub.fixed, hub.exposure}, nil, append([]uintptr{hub.system, hub.minimal, hub.backdrop, hub.tint, hub.glow, hub.motion}, hub.exposureFields[:]...)
	case idRotationHub:
		u := &dashboardRotation
		return []uintptr{u.mode, u.days, u.basis}, append([]uintptr{u.minimum}, u.ratio[:]...), []uintptr{u.hideUnknown}
	case idWelcome:
		return nil, []uintptr{hub.minutes}, []uintptr{hub.split, hub.independent, hub.auto}
	case hubDaylight:
		u := &sunControls
		return []uintptr{u.effect}, []uintptr{u.latitude, u.longitude, u.day, u.night}, []uintptr{u.enabled, u.accent, u.sync}
	}
	return nil, nil, nil
}

func settingsFields(page uintptr) func() {
	combos, edits, checks := settingsInputs(page)
	indices := make([]int, len(combos))
	values := make([]string, len(edits))
	states := make([]bool, len(checks))
	for i, h := range combos {
		indices[i] = selected(h)
	}
	for i, h := range edits {
		values[i] = editText(h)
	}
	for i, h := range checks {
		states[i] = ticked(h)
	}
	return func() {
		combos, edits, checks := settingsInputs(page)
		for i, h := range combos {
			setSelection(h, indices[i])
		}
		for i, h := range edits {
			setText(h, values[i])
		}
		for i, h := range checks {
			setTick(h, states[i])
		}
	}
}
