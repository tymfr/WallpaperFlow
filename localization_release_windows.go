package main

import "strings"

type releaseEntry struct {
	version string
	changes []string
}

// Offline history is bundled with the program. It does not depend on a
// release server, the caller's working directory or an installed help file.
var releaseHistory = []releaseEntry{
	{"2.9.1", []string{"总览显示轮换来源和匹配张数，支持从相册一键切回目录。", "切换来源时刷新各桌面预告，减少跨轮次重复。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"2.9.0", []string{"人物相册默认关闭，开启后按人脸分组，姓名辅助命名。", "智能甄选支持多套计划、自动筛选和人工审核。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"2.8.0", []string{"六种外观、悬浮迷你播放器和个人高分展览。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"2.7.0", []string{"个人审美 6.0 支持权重、留测、样本和回滚。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"2.6.1", []string{"修复重复图片并发写入加密缩略图时偶发的索引失败。", "含个人审美 5.0、私人精选、智能整理和本机迁移。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"2.6.0", []string{"仅迁移审美档案，保留本机目录和授权。", "游戏和会议期间降低后台负载，新增异常启动恢复和离线帮助。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"2.5.0", []string{"智能整理支持虚拟分类、深度查重、画质诊断和整理阶段。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"2.4.0", []string{"私人精选、全屏对比和瀑布流图库新增框选与时间轴。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"2.3.0", []string{"个人审美 5.0 支持多套档案、近期纠偏和逐图分析。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"2.2.0", []string{"审美训练营和报告支持按维度学习、查看趋势和调整标签。", "任务中心支持每日增量甄选、系列优选与按审美重评。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"2.1.0", []string{"全屏左右切图，Ctrl+Z 撤销上次评分。", "按 Ctrl+K 查找图片、相册和功能。", "资源中心新增分析用时估算和数据库检查。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"2.0.3", []string{"工作台图片与右侧预览均支持双击全屏。", "先显示预览，后台载入原图并自动构图。", "调整评分后，精选重新排序期间仍可看图。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"2.0.2", []string{"个人评分低于 60 分时退出主动推荐。", "保存评分后更新工作台，退出前提醒未保存的修改。", "修复短时间连续备份可能重名的问题。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"2.0.1", []string{"修复总览中双击图片偶尔无响应的问题。", "多屏同览时，在双击所在的屏幕全屏查看。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"2.0.0", []string{"个人审美 3.0、新增分项反馈和盲测评估。", "私人精选、多屏组合与图库对比。", "虚拟甄选、隐私控制与增量更新。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"1.8.0", []string{"新增审美 DNA、每日训练与可清除的加密轮廓偏好。", "甄选分组、自然语言相册和图库迁移。", "多屏搭配、单图构图记忆与密码备份。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"1.2.3", []string{"双击总览图片全屏查看，按 F 切换铺满或完整显示。", "可保存个人评分，原 AI 分保留，偏好仅在本机学习。", "横图交给系统显示，竖图保留完整前景。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"1.2.2", []string{"双屏和多屏同览分别显示各张壁纸的 AI 评分。", "未分析的图片显示已有画质分。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"1.2.1", []string{"人像完整显示，竖图保留头顶和下巴。", "人像甄选新增头部贴边提醒。", "优化多屏构图、图库预览和画廊缩放。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"1.2.0", []string{"隐私中心、默认离线、加密配置和私人空间。", "人像偏好学习、隐私检查与组合搜索。", "智能场景与多屏艺术画廊。", "在此离线查看更新历史，无需下载额外组件。"}},
	{"1.1.0", []string{
		"沉浸首页与今日画报，新增审美训练、图库排名与推荐反馈。",
		"新增图库健康中心、AI 主体适配与模型在线安装。",
		"资源中心支持性能调节、自动备份与可选 GitHub 更新。",
		"在此离线查看更新历史，无需下载额外组件。",
	}},
	{"1.0.0", []string{
		"AI 工作台支持美学评分、技术评分、甄选和虚拟分类。",
		"新增中文图文检索、个人推荐与多屏搭配。",
		"模型按需安装，单线程分析，完成或暂停时释放模型。",
		"在此离线查看更新历史，无需下载额外组件。",
	}},
	{"1.0.0-beta.10", []string{
		"首次使用先选图片目录，再设间隔，直接开始轮换。",
		"稍后设置会保留进度，已有配置继续沿用。",
		"在此离线查看更新历史，无需下载额外组件。",
	}},
	{"1.0.0-beta.9", []string{
		"窗口背景跟随所选屏幕壁纸，打开弹窗时虚化主界面。",
		"可在外观与语言中独立关闭壁纸背景。",
		"在此离线查看更新历史，无需下载额外组件。",
	}},
	{"1.0.0-beta.8", []string{
		"弹窗跟随主窗口居中，贴边时避开任务栏。",
		"在此离线查看更新历史，无需下载额外组件。",
	}},
	{"1.0.0-beta.7", []string{
		"总览新增大图、多屏同览和五张可点播的预告。",
		"图库支持连续浏览和多选，迷你播放器跟随壁纸配色。",
		"在此离线查看更新历史，无需下载额外组件。",
	}},
	{"1.0.0-beta.6", []string{
		"卸载时清理本程序的开机启动项，保留其他路径的命令。",
		"在此离线查看更新历史，无需下载额外组件。",
	}},
	{"1.0.0-beta.5", []string{
		"安装包先更新主程序和屏保文件，再移除旧版本。",
		"在此离线查看更新历史，无需下载额外组件。",
	}},
	{"1.0.0-beta.4", []string{
		"修复安装时读取旧设置失败的问题。",
		"在此离线查看更新历史，无需下载额外组件。",
	}},
	{"1.0.0-beta.3", []string{
		"新建图库和甄选数据库占用更少磁盘空间。",
		"旧版数据库可直接使用，保留原编码、标签和播放记录。",
		"在此离线查看更新历史，无需下载额外组件。",
	}},
	{"1.0.0-beta.2", []string{
		"可在此窗口切换版本，离线查看每次更新的内容。",
		"升级前备份已有配置，可在“数据与恢复”选用上个版本的设置。",
		"更新提示支持简体中文、繁体中文和英文，保留原始路径与发布说明。",
		"安装前再次校验文件。如果安装包已改变，需重新检查更新。",
	}},
	{"1.0.0-beta.1", []string{
		"新增桌面总览、独立屏幕设置和多屏壁纸预览。",
		"任务中心支持增量甄选、暂停、继续和失败重试。",
		"新增智能相册、重复图片对比和可选的本地 AI 检索。",
		"提供 Windows 安装包、便携版及可选的资源管理器右键菜单。",
	}},
}

func (entry releaseEntry) notes() string {
	lines := make([]string, len(entry.changes))
	for i, line := range entry.changes {
		lines[i] = "•  " + tr(line)
	}
	return strings.Join(lines, "\r\n")
}

func init() {
	for zh, en := range map[string]string{
		"总览显示轮换来源和匹配张数，支持从相册一键切回目录。":    "Overview shows the source and match count. Switch back to folders in one click.",
		"切换来源时刷新各桌面预告，减少跨轮次重复。":         "Changing sources refreshes every desktop’s queue. Fewer repeats between rounds.",
		"六种外观、悬浮迷你播放器和个人高分展览。":          "Six looks, floating controls and an exhibition of your top ratings.",
		"个人审美 6.0 支持权重、留测、样本和回滚。":       "Taste 6.0 adds custom weights, holdout testing, samples and rollback.",
		"人物相册默认关闭，开启后按人脸分组，姓名辅助命名。":     "Opt in to group faces locally, with metadata as a naming hint.",
		"智能甄选支持多套计划、自动筛选和人工审核。":         "Schedule multiple curation rules and review results.",
		"修复重复图片并发写入加密缩略图时偶发的索引失败。":      "Prevent intermittent thumbnail indexing failures with duplicate photos.",
		"含个人审美 5.0、私人精选、智能整理和本机迁移。":     "Includes Taste 5.0, private picks, smart organization and local transfer.",
		"智能整理支持虚拟分类、深度查重、画质诊断和整理阶段。":    "Organize by category and stage, review duplicate candidates and check quality.",
		"私人精选、全屏对比和瀑布流图库新增框选与时间轴。":      "Private picks, full-screen comparisons, gallery drag selection and timeline.",
		"个人审美 5.0 支持多套档案、近期纠偏和逐图分析。":    "Taste 5.0 adds profiles, recent feedback and individual photo explanations.",
		"仅迁移审美档案，保留本机目录和授权。":            "Transfer taste profiles without replacing local folders or permissions.",
		"游戏和会议期间降低后台负载，新增异常启动恢复和离线帮助。":  "Reduce background work during games and meetings. Added startup recovery and offline help.",
		"审美训练营和报告支持按维度学习、查看趋势和调整标签。":    "Train by dimension, review trends and adjust tags in Taste report.",
		"任务中心支持每日增量甄选、系列优选与按审美重评。":      "Schedule daily curation, keep top photos per series, and re-evaluate past jobs.",
		"全屏左右切图，Ctrl+Z 撤销上次评分。":         "Browse with arrow keys and undo your last rating with Ctrl+Z.",
		"按 Ctrl+K 查找图片、相册和功能。":          "Search photos, albums and actions with Ctrl+K.",
		"资源中心新增分析用时估算和数据库检查。":           "Resource Center now estimates remaining analysis time and checks databases.",
		"工作台图片与右侧预览均支持双击全屏。":            "Double-click Studio cards or the right-hand preview for full screen.",
		"先显示预览，后台载入原图并自动构图。":            "Show a preview while the full photo loads and framing runs in the background.",
		"调整评分后，精选重新排序期间仍可看图。":           "Keep browsing picks while rankings update.",
		"个人评分低于 60 分时退出主动推荐。":           "Photos you rate below 60 leave recommendations.",
		"保存评分后更新工作台，退出前提醒未保存的修改。":       "Refresh ratings on save and confirm before discarding edits.",
		"修复短时间连续备份可能重名的问题。":             "Prevent successive backups from sharing a name.",
		"修复总览中双击图片偶尔无响应的问题。":            "Fixed missed double-clicks on photos in the overview.",
		"多屏同览时，在双击所在的屏幕全屏查看。":           "Open photos full screen on the monitor where you double-click.",
		"个人审美 3.0、新增分项反馈和盲测评估。":         "Taste 3.0 with targeted feedback and blind evaluation.",
		"私人精选、多屏组合与图库对比。":               "Personal picks, monitor sets and gallery comparisons.",
		"虚拟甄选、隐私控制与增量更新。":               "Virtual picks, privacy controls and delta updates.",
		"新增审美 DNA、每日训练与可清除的加密轮廓偏好。":     "Taste DNA, daily comparisons and erasable encrypted contours.",
		"甄选分组、自然语言相册和图库迁移。":             "Grouped picks, natural language albums and library relocation.",
		"多屏搭配、单图构图记忆与密码备份。":             "Display pairing, per-photo framing and password backups.",
		"双击总览图片全屏查看，按 F 切换铺满或完整显示。":     "Double-click to view full screen. Press F for fill or fit.",
		"可保存个人评分，原 AI 分保留，偏好仅在本机学习。":    "Personal ratings retain original AI scores. Learning stays local.",
		"横图交给系统显示，竖图保留完整前景。":            "Windows handles landscapes. Portraits remain fully visible.",
		"双屏和多屏同览分别显示各张壁纸的 AI 评分。":       "See each wallpaper's AI score in multi-display view.",
		"未分析的图片显示已有画质分。":                "Unanalyzed photos show their available quality score.",
		"人像完整显示，竖图保留头顶和下巴。":             "Full portrait framing keeps the head and chin visible.",
		"人像甄选新增头部贴边提醒。":                 "Portrait review flags heads near image edges.",
		"优化多屏构图、图库预览和画廊缩放。":             "Improved panorama, preview and gallery framing.",
		"隐私中心、默认离线、加密配置和私人空间。":          "Privacy controls, offline defaults, protected settings and vault.",
		"人像偏好学习、隐私检查与组合搜索。":             "Portrait preferences, privacy checks and combined search.",
		"智能场景与多屏艺术画廊。":                  "Smart scenes and multi-display art gallery.",
		"沉浸首页与今日画报，新增审美训练、图库排名与推荐反馈。":   "Immersive home, daily journal, taste training, ranks and feedback.",
		"新增图库健康中心、AI 主体适配与模型在线安装。":      "Library health, subject-aware cropping and model downloads.",
		"资源中心支持性能调节、自动备份与可选 GitHub 更新。": "Resource center, scheduled backups and optional GitHub updates.",
		"AI 工作台支持美学评分、技术评分、甄选和虚拟分类。":    "AI Studio adds aesthetic and quality scores, picks and virtual categories.",
		"新增中文图文检索、个人推荐与多屏搭配。":           "Chinese search, personal recommendations and display pairing.",
		"模型按需安装，单线程分析，完成或暂停时释放模型。":      "Optional models run on one thread and unload when paused or finished.",
		"首次使用先选图片目录，再设间隔，直接开始轮换。":       "Choose folders and a time interval to start rotating.",
		"稍后设置会保留进度，已有配置继续沿用。":           "Resume setup later. Existing settings are preserved.",
		"窗口背景跟随所选屏幕壁纸，打开弹窗时虚化主界面。":      "The panel follows the selected wallpaper and softens behind dialogs.",
		"可在外观与语言中独立关闭壁纸背景。":             "Turn off Backdrop separately in Appearance.",
		"弹窗跟随主窗口居中，贴边时避开任务栏。":           "Dialogs open over the main window and stay clear of the taskbar.",
		"总览新增大图、多屏同览和五张可点播的预告。":         "Focus view, multiple displays and five upcoming pictures.",
		"图库支持连续浏览和多选，迷你播放器跟随壁纸配色。":      "Scroll and select in the library. The mini player matches your wallpaper.",
		"卸载时清理本程序的开机启动项，保留其他路径的命令。":     "Uninstall removes this installation’s login command and preserves entries for other paths.",
		"安装包先更新主程序和屏保文件，再移除旧版本。":        "The installer updates the application and screen saver files before removing the previous version.",
		"修复安装时读取旧设置失败的问题。":              "Fixed the installer failing to read previous settings.",
		"新建图库和甄选数据库占用更少磁盘空间。":           "New library and curation databases use less disk space.",
		"旧版数据库可直接使用，保留原编码、标签和播放记录。":     "Existing databases retain their encoding, tags and play history.",
		"在此离线查看更新历史，无需下载额外组件。":          "Read release history offline without extra downloads.",
		"升级前备份已有配置，可在“数据与恢复”选用上个版本的设置。": "Existing settings are backed up before upgrades. Restore them in Data & restore.",
		"当前版本":            "Current version",
		"离线更新历史":          "Offline release history",
		"检查可用更新":          "Check for updates",
		"拾景更新清单 (*.json)": "WallpaperFlow manifest (*.json)",
		"文件选择失败 (0x%X)":   "Could not open the file picker (0x%X)",
		"可在此窗口切换版本，离线查看每次更新的内容。":           "Select a version here to read its release notes offline.",
		"更新提示支持简体中文、繁体中文和英文，保留原始路径与发布说明。":  "Update messages support Simplified Chinese, Traditional Chinese and English. Paths and publisher notes stay unchanged.",
		"安装前再次校验文件。如果安装包已改变，需重新检查更新。":      "If the installer changes before you open it, check for updates again.",
		"新增桌面总览、独立屏幕设置和多屏壁纸预览。":            "Added a dashboard, per-screen settings and multi-display previews.",
		"任务中心支持增量甄选、暂停、继续和失败重试。":           "The task center supports incremental scans, pause, resume and retry.",
		"新增智能相册、重复图片对比和可选的本地 AI 检索。":       "Added smart albums, duplicate comparison and optional local AI search.",
		"提供 Windows 安装包、便携版及可选的资源管理器右键菜单。": "Windows installer, portable build and optional File Explorer action.",
		"请确认安装包来自可信发布方。继续打开安装程序？":          "Only open installers from trusted publishers. Open this installer?",
		"安装前请先完成后台任务，再从托盘退出拾景。":            "Before installing, let background tasks finish and exit WallpaperFlow from the system tray.",
		"无法找到 Windows 安装程序":                "Windows Installer was not found",
		"无法打开 Windows 安装程序":                "Could not open Windows Installer",
		"无法启动更新检查":                         "Could not start the update check",
		"没有权限读取清单或安装包，请检查文件权限。":            "Access denied. Check the permissions on the manifest and installer.",
		"更新检查失败": "Update check failed",
		"发现新版本 %s，已通过 SHA-256 校验。": "Version %s is available. SHA-256 verified.",
		"不支持的版本格式":                 "Unsupported version format",
		"无效的拾景更新清单":                "Invalid WallpaperFlow manifest",
		"安装包名称与版本不符":               "Installer name does not match the version",
		"清单中的 SHA-256 无效":          "Invalid SHA-256 in the manifest",
		"请使用本机安装包":                 "Choose an installer on this computer",
		"无效的安装包文件":                 "Invalid installer file",
		"安装包内容与清单不符，已拒绝更新":         "Update blocked. Installer contents do not match the manifest",
		"请选择本机更新清单":                "Choose a manifest on this computer",
		"只允许 HTTPS 发布源":            "Only HTTPS feeds are supported",
		"更新文件过大":                   "Update file is too large",
		"数字签名验证失败":                 "Digital signature verification failed",
		"更新目录不可用":                  "Update folder is unavailable",
	} {
		english[zh] = en
	}
}
