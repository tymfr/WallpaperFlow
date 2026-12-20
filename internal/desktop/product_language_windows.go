package desktop

func init() {
	for zh, en := range map[string]string{
		"立即分析": "Run now",
		"收藏本栏": "Star section", "图库已更新，请重新选择栏目。": "Library changed. Reopen the section.", "已新增 %d 张收藏。": "Added %d favorites.",
		"资源中心": "Resources", "性能与缓存": "Performance", "自动备份": "Backups", "GitHub 更新": "Updates",
		"审美训练": "Taste training", "图库健康中心": "Library health", "今日画报": "Journal",
		"审美训练 · 20 轮": "Taste training · 20 rounds", "前 5%": "Top 5%", "前 20%": "Top 20%",
		"极致节能": "Power saver", "智能节能": "Smart saver", "均衡模式": "Balanced", "高性能模式": "Performance",
		"关闭动画与额外特效": "Reduce motion and effects", "清理缩略图": "Clear thumbnails", "本地 AI": "On-device AI",
		"图库索引": "Indexed", "已休眠": "Asleep", "模型使用中": "Model loaded", "任务进行中": "Working",
		"性能模式": "Power mode", "内存": "Memory", "图片缓存上限": "Image cache limit",
		"缩略图 %s   ·   渲染 %s":                      "Thumbnails %s   ·   Renders %s",
		"模型 %s   ·   AI 索引 %s   ·   独立存储，不计入图片缓存": "Models %s   ·   AI index %s   ·   Stored outside the image cache",
		"已释放 %s": "Freed %s", "正在统计缓存…": "Measuring cache…", "部分缓存暂时不可用。": "Some files are unavailable.",
		"仅手动分析，限制后台速度并关闭特效":                  "Manual analysis only. Limits background activity and turns off effects.",
		"后台分析等待空闲，手动任务按设置运行":                 "Background AI waits for idle time. Manual tasks follow AI Studio settings.",
		"适度限速，保留电池与全屏保护":                     "Moderate speed with battery and full-screen protection.",
		"解除额外限速，后台任务仍遵守暂停设置":                 "No additional throttling. Background pause settings still apply.",
		"极致节能仅支持手动分析，请先在资源中心切换模式。":           "Switch out of Power saver in Resources to use automatic analysis.",
		"清理本机缩略图？预览会按需读取原图。收藏、模型、评分与原图都会保留。": "Clear thumbnails? Previews will use originals on demand. Favorites, models, scores and pictures are kept.",
		"本机定时备份": "Scheduled local backups", "备份频率": "Frequency", "保留份数": "Copies to keep", "每小时": "Hourly", "每 6 小时": "Every 6 hours", "每天": "Daily", "每周": "Weekly",
		"包含图片路径、配置、收藏、标签、相册与审美偏好，原图及模型不会复制。": "Includes paths, settings, favorites, tags, albums and taste. Excludes images and models.",
		"选择恢复时间": "Recovery point", "恢复前会额外保存当前配置。": "Current settings are backed up before recovery.",
		"暂无本地备份": "No local backups yet", "立即备份": "Back up now", "恢复选定版本": "Restore selected", "打开备份目录": "Open backup folder", "正在备份…": "Backing up…", "本地备份已校验。": "Local backup verified.",
		"此备份有 %d 张收藏、%d 条图片记录。先保存当前配置，在下次启动时恢复所选版本？": "This copy has %d favorites and %d photo records. Save a safety copy and restore at next launch?",
		"已安排在下次启动时恢复。":    "Restore scheduled for next launch.",
		"每天检查 GitHub 正式版": "Check GitHub daily", "自动下载并校验更新包": "Download and verify automatically", "下载并校验": "Download and verify", "离线更新与版本记录": "Offline updates and history", "检查更新": "Check now",
		"启用后会访问 GitHub Releases，不上传图库。安装需要确认。关闭自动检查仍可手动查询。": "Checks contact GitHub Releases. Photos stay on this device. Installation requires confirmation. Manual checks are always available.",
		"安装前再次核验 SHA-256。便携版将打开下载目录。":                       "SHA-256 is checked again before installation. Portable builds open the folder.",
		"可手动检查新版本，自动检查默认关闭。":                                "Automatic checks are off by default. You can check manually.",
		"当前已是最新正式版。":                                        "You have the latest stable version.", "发现新版本 %s，可下载更新。": "Version %s is ready to download.",
		"正在查询 GitHub Releases…": "Checking GitHub Releases…", "正在检查版本并下载可用更新…": "Checking and downloading available updates…",
		"已核对 GitHub SHA-256。安装包可能未签名。退出拾景并打开 %s 的安装向导？": "GitHub SHA-256 verified. The installer may be unsigned. Quit and start the %s setup wizard?",
		"一键安装标准包": "Install standard pack", "在线安装": "Download", "非常喜欢": "Love it", "一般": "Neutral", "减少此类推荐": "Less like this", "不感兴趣": "Not for me",
		"开始审美训练，或在图片详情中告诉拾景你的喜好。":               "Start training or rate photos in their details.",
		"画质 %d  ·  前 %.1f%%  ·  %s 级":           "Quality %d · Top %.1f%% · %s",
		"综合 %d  ·  画质 %d  ·  排名 %d / %d  ·  %s": "Score %d · Quality %d · Rank %d / %d · %s",
	} {
		english[zh] = en
	}
}
