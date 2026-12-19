package main

func init() {
	for zh, en := range map[string]string{
		"隐私中心": "Privacy", "隐私概览": "Overview", "网络与记录": "Network", "本机数据": "Local data",
		"完全离线": "Offline", "标准 · 每次询问": "Ask every time", "自定义权限": "Custom permissions",
		"一键离线": "Go offline", "隐私检查": "Check privacy", "应用锁与私人空间": "App lock and vault", "敏感图片检查": "Review photos", "立即保护": "Protect now",
		"联网权限": "Access policy", "允许后台检查": "Background checks", "模型下载": "Model downloads", "版本检查与更新": "Updates", "更新设置": "Update settings", "本机授权记录": "Permission log", "保留时间": "Retention", "清空记录": "Clear log",
		"1 天": "1 day", "7 天": "7 days", "30 天": "30 days", "仅限 GitHub 发布服务": "GitHub Releases only", "本机目录": "Data folder", "清除播放历史": "Clear history",
		"重置审美": "Reset taste", "清理 AI 索引": "Clear AI index", "管理备份": "Backups", "清除使用记录": "Clear activity", "重置设置": "Reset settings",
		"横图随系统，竖图适配": "Fit portraits only", "头部贴边，请核对原图": "Head near edge, check original", "图片与个性化分析保留在本机": "Analysis stays on this device", "不上传图库、搜索词、审美特征或使用记录": "No uploads of photos, searches, taste or activity.",
		"本地执行": "On this device", "Windows 账户加密": "Windows encryption", "始终禁止": "Blocked", "AI 推理": "AI inference", "配置与定时备份": "Settings and backups", "个人数据外发": "Personal data uploads",
		"系统壁纸缓存和第三方云盘由相应服务管理，请检查同步设置。":  "Review sync settings in Windows and third-party cloud apps.",
		"立即保护会切换安全壁纸并隐藏窗口。可在私人空间设置应用锁。": "Protect now hides windows and switches to a safe wallpaper.",
		"仅管理本机数据": "Local storage", "模型文件": "Models", "AI 特征": "AI features", "图片缓存": "Image cache", "定时备份": "Snapshots",
		"完全离线会撤销下载授权，已安装的模型可继续使用。":    "Offline mode cancels downloads. Installed models remain available.",
		"授权记录表示允许或阻止的操作，不等同于实际传输量。":   "Log entries reflect decisions, not network traffic.",
		"缩略图、索引和渲染缓存为本机文件，不在配置加密范围内。": "Thumbnails, indexes and renders are stored locally without settings encryption.",
		"清理不删除原图。旧版备份或已导出副本需另行管理。":    "Originals are kept. Manage old backups and exported copies separately.",
		"清空本机联网授权记录？":                 "Clear this device's permission log?", "已授权": "Allowed", "已阻止": "Blocked", "下载通用模型": "Download models", "保留期内没有联网授权或拦截记录。": "No network permission events in this period.",
		"已应用网络权限，旧授权已撤销。":                     "Updated permissions. Prior grants revoked.",
		"当前为完全离线模式，请在隐私中心调整网络权限，或使用离线文件。":     "Access blocked. Review permissions or use offline files.",
		"仅本次允许连接 GitHub 下载通用模型？图片、标签与偏好留在本机。": "Download models from GitHub once? Photos, tags and preferences stay local.",
		"仅本次允许连接 GitHub 检查或下载安装包？":            "Allow a GitHub update request this time?",
		"已清除选定记录。": "Selected records cleared.", "下次启动时重置。": "Reset scheduled for next launch.",
		"检查通过。已检查图库根目录和现有配置的加密标识。": "Checked local library roots and settings encryption headers.",
		"仅在本机保存，跨设备配置发送已禁用。":       "Settings stay local. Sending to other devices is disabled.",
	} {
		english[zh] = en
	}
}
