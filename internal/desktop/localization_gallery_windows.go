package desktop

import (
	"errors"
	"fmt"
	"strings"
)

const galleryDetailFormat = "%s\n\n尺寸    %d × %d   ·   %.2f MB\n相机    %s\n拍摄    %s\n添加    %s\n播放    %d 次   ·   最近 %s\n主色    %s\n标签    %s\n\n画质评分    %d / 100\n推荐分数    %.0f / 100\n%s"

const (
	clipDownloadFormat = "正在下载模型    %.1f / 89.1 MB"
	clipScanFormat     = "正在识别   %d / %d"
	clipResultFormat   = "已识别 %d 张，失败 %d 张。\r\n%s"
)

func init() {
	for zh, en := range map[string]string{
		"不支持的模型输出格式。":        "Unsupported model output format.",
		"模型没有返回特征向量。":        "The model returned no feature vector.",
		"无有效特征。":             "No valid features were found.",
		galleryHelp:          "Search by name, folder, tag, category, resolution or date. Separate filters with spaces to match all of them.\n\nUse =, >, >=, < or <=. File size accepts B, KB, MB or GB and defaults to MB.\n\nsize>1.5MB size<=8MB    File size\nwidth>=1920 height>=1080    Dimensions\npixels>=2073600    Pixel count\nplays=0    Never played\nadded=2026-12-18    Local creation date\nadded>=2026-12-01 added<2027-01-01    Date range\nquality>=90    Quality from 0 to 100\n\nText matching also uses names and tags. History restores a group. Single-image actions use its first photo.",
		galleryDetailFormat:  "%s\n\nSize    %d × %d   ·   %.2f MB\nCamera    %s\nTaken    %s\nAdded    %s\nPlays    %d    ·    Last %s\nColor    %s\nTags    %s\n\nQuality    %d / 100\nPreference    %.0f / 100\n%s",
		"%d / %d 页  ·  %d 项": "%d / %d  ·  %d items",
		"%d × %d   ·   %.2f MB   ·   添加 %s   ·   播放 %d 次   ·   %s": "%d × %d   ·   %.2f MB   ·   Added %s   ·   %d plays   ·   %s",
		"历史组共 %d 张，点击“恢复整组”同时恢复各屏壁纸。首图添加于 %s，单图操作仅针对首图。":           "%d images. Restore applies the group. First photo added %s. Single-image actions use that photo.",
		"历史组 %d   ·   %d 张   ·   整组恢复":                             "Set %d  ·  %d photos",
		"屏幕 %d  ·  %s": "Screen %d  ·  %s",
		"设置到屏幕 %d":     "Apply to screen %d",
		" · 锁定":        " · Locked", "   ·   预测标签 ": "   ·   Predicted ", "   ·   重复于 ": "   ·   Same as ", "   ·   近似 ": "   ·   Similar to ",
		"无法读取 · ": "Unreadable · ",
		"无法读取":    "Unreadable", "待识别": "Pending", "暂不可用": "Unavailable", "中性色": "Neutral", "暗调": "Dark", "明亮": "Bright", "简约": "Minimal", "冷色调": "Cool", "暖色调": "Warm", "绿色调": "Green",
		"图库未启动": "Library offline", "已索引 %d / %d": "Indexed %d / %d", "正在准备图库": "Preparing library", "索引已取消，点重新扫描可恢复": "Indexing stopped. Click Rescan to resume.",
		"日期格式应为 added=2026-12-18。": "Use added=2026-12-18 for dates.",
		"筛选条件 %q 无效，请查看筛选说明。":      "Invalid filter %q. See Filters.",
		"当前图片已更改，请确认标签后重试。":        "The selected photo changed. Review its tags and try again.",
		"每个标签最多 64 个字符":            "Use up to 64 characters per tag.", "每张图片最多 32 个标签": "Use up to 32 tags per photo.",
		"拍摄": "Taken", "相机": "Camera", "添加": "Added", "主色": "Color", "未知": "Unknown",
		"播放    %d 次    ·    %s": "%d plays    ·    %s", "画质    %s    ·    %d / 100": "Quality    %s    ·    %d / 100", "推荐    %.0f / 100": "Preference    %.0f / 100",
		"暂缓至 ":           "Snoozed until ",
		"移除“%s”？原图片将保留。": "Remove “%s”? Original files will stay.",
		"请先为自定义相册添加图片。":  "Add images to the album first.",
		"当前相册没有可用图片，请检查索引和筛选条件。": "No eligible images. Check the index and filters.",
		"请填写 1 至 64 个字符的相册名称。":   "Use 1 to 64 characters for an album name.",
		"请先选择相册和图片。":             "Choose an album and a photo first.",
		"无法显示图片 (%d)":            "Cannot display image (%d)", "图片尺寸无效或过大": "Unsupported image size", "无法打开图片画布 (%d)": "Cannot create canvas (%d)", "图片绘制失败 (%d)": "Cannot draw image (%d)", "，按 Esc 返回": ". Press Esc to return.",
		"第 %d 组  ·  %d 张    %s": "Set %d  ·  %d photos    %s", "共 %d 组   ·   其余文件约 %.1f MB   ·   优先保留收藏和画质较高的图片": "%d groups   ·   Others %.1f MB   ·   Favorites and quality first",
		"共 %d 条操作记录   ·   选择一条仍在回收站的记录恢复":  "%d records   ·   Select an item in the bin to restore it.",
		"%d 分    %d × %d    %.2f MB    %s": "%d pts    %d × %d    %.2f MB    %s",
		"  ·  %d 分    %d × %d":             "  ·  %d pts    %d × %d",
		"保留   ":                            "Keep   ", "选中   ": "Selected   ", "读取记录失败 · ": "Cannot read records · ", "恢复于 ": "Restored ",
		"本组其余文件 %.2f MB。移入拾景回收站后仍占用磁盘空间。": "Other files total %.2f MB. Files in the bin still use disk space.",
		"恢复到原位置？\n": "Restore to original location?\n", "记录已变化，请刷新。": "Records changed. Refresh to continue.",
		"确认移到拾景回收站？\n可在「重复管理 → 回收记录」恢复。保留副本仍占用原盘空间。\n": "Move to the WallpaperFlow bin?\nRestore under Duplicates → Bin history. Files will still use disk space.\n",
		"\n保留   ": "\nKeep   ", "\n移入   ": "\nMove   ", "\n请逐张核对，同组近似图片可能是不同作品。\n": "\nCheck each photo. Similar images may be different works.\n",
		"不能回收保留项、正在显示的图片、安全壁纸或收藏图片。\n%s":     "Cannot move an item marked to keep, active wallpaper, privacy image or favorite.\n%s",
		"单次最多回收 50 张，请分批选择。":                 "Move up to 50 images at once.",
		"回收记录中的路径无效。":                        "Invalid path in recovery record.",
		"图片已恢复。":                             "Photo already restored.",
		"请选择回收记录。":                           "Select a recovery record.",
		"文件类型或大小已变化，请重新扫描。":                  "File type or size changed. Rescan first.",
		"文件已变化，请重新扫描后再操作。":                   "File changed. Rescan first.",
		"回收站位置不是普通目录。":                       "Invalid bin folder.",
		"不在当前图库内的普通图片路径。":                    "Choose a valid local image in this library.",
		"图片已在回收站内。":                          "Already in the bin.",
		"不移动链接或重解析目录内的图片。":                   "Cannot move images through links or reparse points.",
		"原位置不可用或已存在同名文件，未覆盖：%w":              "Location unavailable or occupied. No overwrite. %w",
		"图片已恢复，更新记录失败：%w":                    "Photo restored. Cannot update history. %w",
		"图片信息已变化或索引未完成，请重新扫描。":               "Image metadata changed or indexing incomplete. Rescan first.",
		"保留图片不可用：%w":                         "Cannot access the image to keep. %w",
		"已移入 %d 张。正在使用的图片已跳过。":               "Moved %d photos. Skipped images in use.",
		"已移入 %d 张，遇到错误后停止：%w":                "Moved %d photos, then stopped. %w",
		"将在本地识别 %d 张图片，并保存预测标签。手动标签和原图保持不变。": "Analyze %d photos locally and save suggested tags? Manual tags and originals will stay.",
		clipScanFormat:     "Analyzing   %d / %d",
		clipResultFormat:   "Tagged %d photos, %d failed.\r\n%s",
		clipDownloadFormat: "Downloading model    %.1f / 89.1 MB",
		"模型验证失败，请使用指定的 CLIP ViT-B/32 量化视觉模型。": "Model verification failed. Use the specified CLIP ViT-B/32 quantized vision model. ",
		"下载未完成，请更换来源或离线导入。":                   "Download failed. Choose another source or import a local file. ",
		"模型目标不是普通文件。":                         "Invalid destination file.", "模型目录已有未通过验证的文件，请检查后重试。": "An unverified file exists in the model folder. Check it first.",
		"请填写离线模型路径。":         "Enter a local model path.",
		"无法取得 ONNX Runtime。": "ONNX Runtime unavailable.",
		"图片索引已变化，请刷新后重试。":    "The index changed. Refresh to continue.",
		"图库已关闭。":             "Library closed.", "图库已停止": "Library stopped", "图库未就绪": "Library unavailable", "图片尚未完成索引": "Image not indexed yet",
		"请选择本地图片。": "Choose a local image.", "无法打开原图。": "Cannot open the original.", "原图已移动或不可用。": "Original missing or moved.",
	} {
		if _, ok := english[zh]; !ok {
			english[zh] = en
		}
	}
}

// Only localize known application messages. A path, tag or OS error must not
// be transformed even when the selected language is Traditional Chinese.
func galleryMessage(text string) string {
	if _, ok := english[text]; ok {
		return tr(text)
	}
	return text
}
func galleryError(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	if strings.HasPrefix(text, "筛选条件 ") {
		var token string
		if n, _ := fmt.Sscanf(text, "筛选条件 %q", &token); n == 1 {
			return fmt.Sprintf(tr("筛选条件 %q 无效，请查看筛选说明。"), token)
		}
	}
	if cause := errors.Unwrap(err); cause != nil {
		prefix, ok := strings.CutSuffix(text, cause.Error())
		if ok {
			return galleryMessage(prefix) + galleryError(cause)
		}
	}
	return galleryMessage(text)
}
func galleryDisplayDate(ts int64) string {
	if ts <= 0 {
		return tr("未知")
	}
	return galleryDate(ts)
}
func galleryRecommendation(s string) string {
	parts := strings.Split(s, " · ")
	for i, p := range parts {
		if date, ok := strings.CutPrefix(p, "暂缓至 "); ok {
			parts[i] = tr("暂缓至 ") + date
		} else {
			parts[i] = galleryMessage(p)
		}
	}
	return strings.Join(parts, " · ")
}
func galleryIndexProgress(raw string) string {
	head, suffix, extra := strings.Cut(raw, " · ")
	var done, total int
	if n, _ := fmt.Sscanf(head, "已索引 %d / %d", &done, &total); n == 2 {
		head = fmt.Sprintf(tr("已索引 %d / %d"), done, total)
	} else {
		head = galleryMessage(head)
	}
	if extra {
		return head + " · " + suffix
	}
	return head
}
func galleryCategory(item CatalogItem) string {
	if len(item.Tags) > 0 || item.Predicted != "" {
		return item.Category
	}
	return galleryMessage(item.Category)
}
func albumNameForList(a album) string {
	if a.Query == "" {
		return a.Name
	}
	for _, preset := range albumDefaults().Albums {
		if preset.Name == a.Name && preset.Query == a.Query {
			return tr(a.Name)
		}
	}
	return a.Name
}
