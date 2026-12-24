package desktop

import "strings"

const (
	guideHow = 4490 + iota
	guideFAQ
	guideTopic
	guideBody
)

type offlineTopic struct {
	zh, en         string
	steps, stepsEN []string
}

var offlineGuide = [2][]offlineTopic{
	{
		{"首次使用 · 两步开始轮换", "First run · Start in two steps",
			[]string{
				"1   选择或拖入本机图片文件夹。会自动检查子目录，至少需要两张可用图片才能轮换。也可先试用内置示例。",
				"2   设置轮换间隔，默认 5 分钟。点击「开始轮换」。开机启动和多屏设置都可以稍后调整。",
				"在拾景内按 Ctrl+K，输入图片名、标签或功能名，选中结果后按 Enter。"},
			[]string{
				"1   Choose or drop local folders. Subfolders are included. Rotation needs two usable photos. Try the built-in samples if you prefer.",
				"2   Choose an interval (default 5 minutes), then start rotation. Login and display options can wait.",
				"In WallpaperFlow, press Ctrl+K to find a photo, tag or action. Select a result and press Enter."}},
		{"5.9 · 从找图到归档", "5.9 · Search and archive",
			[]string{"在首页搜索框输入「近三个月评分超过 90 分」，点「一句话找图」，核对条件，保存为相册或直接轮换。", "桌面 → 播放记录 → 轮换洞察可解释未参与的原因。整组历史可恢复多屏搭配。", "选片 → 摄影学习 → 摄影工作台 → 更多工具 → 调整预览可以对照原片试调。图库 → 清理与归档 → 归档助手按分组复制照片，设置 → 任务与维护 → 扩展与性能可编辑归档规则。"},
			[]string{"Use the home search box, preview the interpreted rules and save a smart album.", "Open Rotation insights to check exclusions. Use Set history to restore a multi-monitor group.", "Compare two photos in Photo review. Archive assistant copies grouped photos. Edit rules under Extensions & performance."}},
		{"4.x · 从喜好到复拍", "4.x · From taste to practice",
			[]string{"在「选片 → 个人审美」查看喜欢的照片与图库的差异。想看到更多风格，可提高探索比例。", "全屏按 T 进入「我也想拍」，按建议调整机位。拍完对照两张照片，把下次要改的地方写入练习笔记。", "「图库 → 文件与版本 → 星级与色标」可按星级和色标选图。RAW、HEIC、AVIF 和 WebP 需要系统支持相应格式。"},
			[]string{"Compare likes with your library under Picks → Personal taste. Raise exploration for variety.", "Press T in full screen to plan a shot. Compare the result and save your notes.", "Filter by rating or color in Assets. RAW, HEIC, AVIF and WebP depend on installed codecs."}},
		{"4.x · 桌面、离线与恢复", "4.x · Spaces, offline access and restore",
			[]string{"「桌面 → 多屏与场景 → 桌面空间」可为当前虚拟桌面设置画面偏好和轮换间隔。选跟随全局可撤销本桌面的设置。", "「图库 → 文件与版本 → 离线图库与 NAS」搜索缓存。需要导入时，先在隐私中心选逐次询问，再确认从映射盘复制到本机。", "在「设置 → 任务与维护 → 产品维护」保存索引快照。恢复会先备份当前索引，下次启动生效。快照不包含原片。"},
			[]string{"Set the mood and interval for this virtual desktop in Spaces. Use default clears the override.", "Browse cached previews under Offline & NAS. Select Ask every time in Privacy and confirm before importing from a mapped drive.", "Save an index snapshot in Maintenance. Restore runs at next launch after a safety backup. Keep separate backups of original files."}},
		{"桌面 → 作品欣赏 → 私人精选", "Desktop → Showcase → My picks",
			[]string{
				"打开「桌面 → 作品欣赏 → 私人精选」。在「今日必看」浏览今日推荐，或到「新图速递」查看近期新图。",
				"「我的殿堂」展示你打过 95 分及以上的作品。「待我评审」适合补充个人评分。",
				"多屏可打开「今日搭配」预览组合。确认显示器已解锁并使用独立壁纸后，再点「应用整组」。"},
			[]string{
				"Go to Desktop → Showcase → My picks for today's recommendations and recent additions.",
				"Your hall contains photos you rated 95 or above. Review unrated photos to refine recommendations.",
				"Preview a set for multiple monitors. Unlock the displays and use independent wallpapers before applying a set."}},
		{"选片 → 个人审美 → 档案与报告 → 审美档案与推荐解释", "Picks → Personal taste → Profiles and recommendation details",
			[]string{
				"在「选片 → 个人审美 → 档案与报告 → 审美档案」新建或切换档案。先保存或撤销全屏里的评分，再切换。",
				"双击图片进入全屏，按 E 打开「推荐解释」。选择具体原因并保存，也可查看相似图。按 B 可快速反馈。",
				"打开「审美报告」回顾偏好变化，用「独立盲测」检验推荐。更换档案后请核对当前档案名。"},
			[]string{
				"Create or switch a profile under Picks → Personal taste → Profiles. Save or discard pending ratings before switching.",
				"Double-click a photo and press E for an explanation. Save a reason or inspect similar photos. Press B for quick feedback.",
				"Review your taste report or try a blind test. Check the active profile after switching."}},
		{"全屏看图 · 评分与对比", "Fullscreen · Ratings and comparison",
			[]string{
				"F11 全屏，滚轮翻图，Ctrl + 滚轮缩放。L 胶片，I 信息，F5 放映，N 换屏，O 更多。",
				"空格收藏，J 查看脸部细节，W 设置壁纸。C 双图、Q 四图对比，单击对比图查看原图，Esc 返回。",
				"输入 0–100 或按 V 快评。按 Enter 或点击「保存评分」才提交。Ctrl+Z 撤销本次看图中最近一次评分。"},
			[]string{
				"F11 full screen. Scroll to browse, Ctrl + scroll to zoom. L filmstrip, I info, F5 play, N display, O options.",
				"Space favorites, J inspects faces, W sets wallpaper. C compares two, Q compares four. Click a photo to inspect it. Esc returns.",
				"Type 0–100 or use V. Press Enter or Save to commit. Ctrl+Z undoes the last rating in this session."}},
		{"图库 → 搜索与分类 → 智能整理与批量操作", "Library → Find and organize → Organize and batch actions",
			[]string{
				"在「图库 → 我的图库」切换瀑布流。1 / 2 / 3 调整缩略图，按 T 按添加月份跳转。悬停后点击分数可快评。",
				"拖动框选或按住 Ctrl 多选，右键复制、移动或回收。收藏、正在使用的壁纸会受到保护。",
				"打开「图库 → 搜索与分类 → 智能整理」，选择目录并用「组合搜索」筛选。可设置整理阶段、对比参考图，或另存为虚拟相册。"},
			[]string{
				"In My library, switch to waterfall. Use 1 / 2 / 3 for size and T to jump by month added. Hover and click a score to rate.",
				"Drag to select or Ctrl-click, then right-click to copy, move or recycle. Favorites and active wallpapers are protected.",
				"Go to Library → Find and organize → Organize to filter a folder, change stages, compare references or save a virtual album."}},
		{"设置 → 任务与维护 → 任务中心 · 每日甄选", "Settings → Tasks and maintenance → Tasks · Daily picks",
			[]string{
				"新建图片甄选任务，选择本机来源，按需要设置每个系列保留的张数和个人审美模式。",
				"在「每日计划」输入本机时间，例如 08:30。默认只建虚拟相册，保存计划后按增量方式运行。",
				"在历史任务中点「按审美重评」，会用最新本机模型与评分重新甄选来源，原文件和旧报告保留。"},
			[]string{
				"Create a curation task with a local source. Choose a per-series limit and the desired personal scoring mode.",
				"Enter a local time, e.g. 08:30. Save a daily plan for incremental runs. Album-only output is the default.",
				"Re-evaluate a previous task with current local ratings and models. Originals and earlier reports are retained."}},
		{"跨设备迁移 · 仅迁移审美", "Switch devices · Taste only",
			[]string{
				"1   原电脑打开「隐私中心 → 本机数据 → 密码备份与恢复 → 仅迁移审美」。勾选后两次输入至少 8 个字符的密码，保存密码备份。",
				"2   把备份带到新电脑，在同一页面勾选「仅迁移审美」。在第一行输入密码，点「从备份恢复」，选文件并确认，重启拾景生效。",
				"跨设备迁移仅替换审美，保留本机设置。恢复前会备份。照片需另行迁移。"},
			[]string{
				"1   On the old PC open Privacy → Local data → Password backup. Check Taste only, enter the same password twice (8+ characters) and save.",
				"2   Bring the backup to the new PC. Check Taste only on the same page, enter the password on line one and restore the file. Restart the app.",
				"This replaces taste data only and preserves local settings. Back up the destination's taste data first. Move photos separately."}},
		{"轮换快捷键与离线使用", "Rotation shortcuts and offline use",
			[]string{
				"轮换图片和阅读本帮助无需联网。照片和偏好在本机处理。使用 AI 模型前需在本机准备对应模型。",
				"从设置中心打开「快捷键」，也可按 Ctrl+K 搜索「快捷键」。当前设置如下。"},
			[]string{
				"Rotation and this guide work offline. Photos and preferences are processed locally. AI features need the corresponding model installed on this PC.",
				"Use Ctrl+K to find Shortcuts and change global previous / next keys. Current settings follow."}},
	},
	{
		{"为什么没有换图？", "Why did rotation stop?",
			[]string{"确认目录内至少有两张可用图片，轮换未暂停。检查智能场景、显示器锁定和仅收藏筛选。", "只有一张可用图片时，可先选「只设这一张」。需要连续轮换时再添加其他目录。"},
			[]string{"Check that two usable photos are available and playback is not paused. Check scenes, locked screens and favorites-only mode.", "For one photo, choose a static wallpaper. Add another folder to start rotating."}},
		{"找不到图片或私人精选为空？", "Missing photos or empty picks?",
			[]string{"检查目录是否绑定，等待任务中心的图库索引完成。用 Ctrl+K 搜索文件名，或先清空图库筛选。", "个人评分低于 60 分的图片退出主动推荐，仍可在图库中查找。私密图片和待复核敏感图片不会进入私人精选。"},
			[]string{"Verify your folders and wait for indexing. Search by filename with Ctrl+K or clear the library filter.", "Personal scores below 60 remove a photo from active recommendations. It remains in your library. Private photos and pending sensitive items are excluded from picks."}},
		{"快评后分数为什么没有变化？", "Why didn't my quick rating stick?",
			[]string{"全屏输入数字或按 V 只是修改待保存分数。请按 Enter 或点击「保存评分」，再切图。原 AI 分数会保留。", "如果当前图片还未完成索引，请稍后再试。检查是否选中了正确的审美档案。"},
			[]string{"Typing or using V in fullscreen stages a rating. Press Enter or Save before switching. The original AI score is kept.", "Wait for indexing if needed and make sure the right profile is active."}},
		{"每日甄选为什么没执行？", "Why didn't my daily plan run?",
			[]string{"计划按本机时间并在拾景运行时执行。错过多天后只补最近一次。请确认来源目录可用，隐私锁已解除。", "同一来源不可同时监听和定时甄选。检查任务是否暂停或仍在运行，使用 AI 甄选还需要本机模型。"},
			[]string{"The app must be running. The schedule uses local time and catches up once. Unlock the app and check that the source is available.", "A source cannot be watched and scheduled simultaneously. Check unfinished tasks and local AI models."}},
		{"回收的图片在哪里？", "Where are recycled photos?",
			[]string{"打开「图库 → 拾景回收站」，或在「图库 → 搜索与分类 → 智能整理」打开拾景回收站。", "恢复前请确认原目录可用，且原位置没有同名文件。回收站内的图片仍占用原磁盘空间。"},
			[]string{"Open recycle history under Library → Recycle bin or Library → Find and organize → Organize.", "The original folder must be available and the filename free. Recycled photos still occupy space on their original drive."}},
		{"密码备份包含照片吗？", "Does a backup include photos?",
			[]string{"密码备份不含照片。请单独保管原图和备份密码，忘记密码无法恢复。", "仅需在另一台电脑继承偏好时，请使用「仅迁移审美」。该选项会替换目标电脑的审美数据，保留本机设置。"},
			[]string{"Password backups exclude photos. Keep originals separately. A forgotten password cannot be recovered.", "Use Transfer taste only to replace preferences on the new PC without changing that PC's settings."}},
	},
}

func offlineText(section, index int) string {
	if section < 0 || section >= len(offlineGuide) || index < 0 || index >= len(offlineGuide[section]) {
		return ""
	}
	topic := offlineGuide[section][index]
	steps := topic.steps
	if appearance.Language == 2 {
		steps = topic.stepsEN
	}
	lines := make([]string, len(steps))
	for i, line := range steps {
		lines[i] = tr(line)
	}
	if section == 0 && index == len(offlineGuide[0])-1 {
		lines = append(lines, shortcutHelp())
	}
	return strings.Join(lines, "\r\n\r\n")
}

func setupOfflineGuide() {
	h := hub.window
	hubLabel(tr("离线帮助中心")+"  ·  "+productVersion, 26, 22, 300, true)
	hub.operations = hubBtn(guideHow, "常用操作", 323, 15, 127)
	hub.questions = hubBtn(guideFAQ, "常见问题", 461, 15, 129)
	hub.topic = formCombo(h, 26, 67, 564, nil, guideTopic)
	hub.article = formControl(h, "EDIT", "", 0x210844, 26, 116, 564, 220, guideBody)
	send(hub.article, 0x30, smallFont, 1)
	showOfflineSection(0)
	hubBtn(hubUpdates, "版本与更新", 26, 387, 133)
	hubBtn(hubReport, "导出诊断", 171, 387, 131)
	hubBtn(hubFeedback, "反馈", 314, 387, 121)
	hubBtn(hubSettings, "数据与恢复", 447, 387, 143)
}

func showOfflineSection(n int) {
	if n < 0 || n >= len(offlineGuide) {
		return
	}
	hub.section = n
	tabs := []string{tr("常用操作"), tr("常见问题")}
	tabs[n] = "●  " + tabs[n]
	setText(hub.operations, tabs[0])
	setText(hub.questions, tabs[1])
	var titles []string
	for _, t := range offlineGuide[n] {
		name := tr(t.zh)
		if appearance.Language == 2 {
			name = t.en
		}
		titles = append(titles, name)
	}
	setRawChoices(hub.topic, titles)
	setSelection(hub.topic, 0)
	updateOfflineArticle()
}

func updateOfflineArticle() {
	setText(hub.article, offlineText(hub.section, selected(hub.topic)))
	send(hub.article, 0xb1, 0, 0)
	send(hub.article, 0xb7, 0, 0)
}

func init() {
	english["常用操作"] = "How to"
	english["离线帮助中心"] = "Offline help"
	english["本机处理 · 离线可用"] = "Local · Offline"
	english["首次使用可先试用示例，随时能添加自己的图片。"] = "Try the samples first. Add your own photos at any time."
	english["首次使用可先用默认值，开始后按 Ctrl+K 查找功能。"] = "Try the defaults. Press Ctrl+K to find tools later."
	english["在「设置 → 帮助与更新 → 帮助与关于」查看离线说明。"] = "Offline guide in Settings → Help and updates → Help."
}
