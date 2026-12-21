package desktop

func init() {
	for zh, en := range map[string]string{
		"桌面与画廊": "Wallpapers and exhibitions", "冷暖对比": "Warm and cool", "本屏相册": "Screen album", "配置本屏": "Configure", "相册匹配 %d 张": "%d album matches",
		"历史与搭配": "History & pairing", "沉浸画廊": "Exhibition", "绑定本屏": "Set album", "应用搭配": "Set pairing", "图标在左侧": "Icons on left", "图标在右侧": "Icons on right", "左侧多列图标": "Wide left margin", "不预留图标区": "No icon margin",
		"启用主体裁剪": "Smart framing", "全部记录": "All visits", "今天": "Today", "昨天": "Yesterday", "最近 7 天": "Last 7 days", "最近 30 天": "Last 30 days", "音乐与放映设置": "Music and settings", "全屏放映": "Play full screen",
		"那年今日 · 往年同日": "On this day", "请先使用独立壁纸并退出场景目录。": "Use separate wallpapers and leave scene folders first.", "相册已变更，请刷新。": "Album changed. Refresh this page.", "该相册在绑定目录中暂无可用图片。": "No eligible images in the album under your folders.", "请返回原桌面并解锁显示器。": "Return to the original desktop and unlock displays.",
		"跟随目录或全局相册": "Use folder or global album", "绑定的相册已移除，请重新选择。": "This album was removed. Choose another.", "点击恢复整组。仅列出当前桌面，较早记录每 3 小时保留一组。": "Click to restore this desktop. Older sets are sampled every 3 hours.",
		"索引或解码失败": "Index or decode error", "已排除或仅收藏模式": "Excluded or favorites only", "不在本屏目录": "Outside this folder", "不符合本屏相册": "Not in screen album", "当前策略不统计轮次": "Rounds unavailable", "等待本轮展示": "Upcoming", "本轮已展示": "Seen this round", "近期已看，延后展示": "Recently seen", "重复内容或锁屏占用": "Duplicate or pinned", "等待队列更新": "Pending update", "暂缓推荐": "Snoozed", "等待隐私复核": "Needs privacy review", "低评分或已屏蔽推荐": "Low rating or blocked", "未参与": "Excluded",
		"选中上方数字查看原因，点击文件名全屏浏览。": "Select a count for details. Click a filename for full screen.", "当前策略不统计轮次，请在轮换管理中选择策略。": "Choose a rotation strategy to track progress.", "此屏已锁定，以下为解锁后的来源范围。": "Locked screen. Showing the source after unlocking.",
		"展览按本机策展规则筛选。空格暂停，T 时钟，D 日期，I 参数。": "Local selection. Space pauses. T clock, D date, I photo data.", "已更新本屏来源，下次轮换生效。": "Source updated for the next rotation.", "已更新多屏搭配。": "Pairing updated.", "已启用主体裁剪，下次换图时生效。": "Smart framing starts at the next change.", "已恢复整组壁纸。": "Wallpaper set restored.",
		"专属相册优先于目录。主体裁剪为图标与任务栏预留空间，保留手动构图。": "Albums take priority. Framing respects icon and taskbar margins and manual crops.", "那年今日按 EXIF 拍摄日期匹配，不使用文件修改时间。": "On this day uses the EXIF capture date only.", "暂无记录": "No records", "没有往年同日的拍摄记录。可切换至其他主题。": "No anniversaries today. Try another theme.",
	} {
		english[zh] = en
	}
}
