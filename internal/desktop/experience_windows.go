package desktop

const (
	idSmartShelf = 22101 + iota
	idPersonalLab
	idAskLibrary
	idCoverageLab
	idSceneHistory
	idMemoryRoom
	idMasterPhoto
	idArchiveDesk
	idExtensions
)

func v5NavItems(group int) []navItem {
	switch group {
	case 0:
		return []navItem{{idCoverageLab, "轮换洞察"}, {idSceneHistory, "整组历史"}}
	case 1:
		return []navItem{{idSalon, "私人策展人"}, {idMemoryRoom, "那年今日"}, {idSalonTaste, "审美画像 2.0"}, {idPersonalLab, "个性化学习"}}
	case 2:
		return []navItem{{idSmartShelf, "智能分类"}, {idArchiveDesk, "归档助手"}}
	case 3:
		return []navItem{{idAskLibrary, "用一句话找图"}, {idSalonTaste, "审美画像 2.0"}, {idPersonalLab, "个性化学习"}}
	case 4:
		return []navItem{{idMasterPhoto, "摄影诊断"}}
	case 5:
		return []navItem{{idAskLibrary, "用一句话找图"}, {idMemoryRoom, "那年今日"}}
	case 6:
		return []navItem{{idExtensions, "扩展与性能"}}
	}
	return nil
}
func v5Windows() []uintptr {
	return []uintptr{salonWindow(), intelligenceWindow(), wallLabWindow(), craftWindow()}
}
func experienceCommand(id uintptr) error {
	if privateMode() || vaultLocked() {
		return nil
	}
	if id != idExtensions && !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	switch id {
	case idMasterPhoto:
		return openPhotoStudio("", idMasterPhoto)
	case idArchiveDesk, idExtensions:
		return openCraft(id)
	case idCoverageLab, idSceneHistory, idMemoryRoom:
		return openWallLab(int(id - idCoverageLab))
	case idSmartShelf, idPersonalLab, idAskLibrary:
		return openIntelligence(int(id - idSmartShelf))
	}
	return nil
}
func init() {
	for zh, en := range map[string]string{
		"全新首页与智能分类，支持用一句话找图。": "A new home, smart categories and search by description.", "新增个性化学习、轮换洞察、整组历史和那年今日。": "Personal learning, rotation insights, set history and On this day.", "摄影诊断支持对比试调，归档助手支持本地规则扩展。": "Photo proofing and local archive extensions.",
		"私人策展人": "Private curator", "审美画像 2.0": "Taste profile 2.0", "轮换洞察": "Rotation insights", "整组历史": "Set history", "那年今日": "On this day", "个性化学习": "Personal learning", "智能分类": "Smart categories", "归档助手": "Archive assistant", "用一句话找图": "Find by description", "摄影诊断": "Photo review", "扩展与性能": "Extensions & performance",
	} {
		english[zh] = en
	}
}
