package desktop

import (
	"fmt"
	"strings"
	"time"
)

func init() {
	for zh, en := range map[string]string{
		"AI 人像甄选":      "Portrait AI",
		"私密或待复核图片":     "Private or pending review",
		"请选择本机非同步文件夹。": "Select a local folder without cloud sync.",
		"人像专训":         "Portrait training",
		"综合训练":         "All styles",
		"自动学习":         "Auto learn",
		"我的人像精选":       "Portrait matches",
		"AI · 人像审美":    "AI · Portrait taste",
		"AI · 我的审美":    "AI · My taste",
		"人像样本目录":       "Portrait examples",
		"人像样本已更新，自动排除各级甄选目录。":            "Examples updated. Curation folders are skipped at any depth.",
		"请先分析至少两张人像":                     "Analyze two portraits first",
		"比较整张人像作品的风格、构图和氛围。选择只影响你的个人推荐。": "Compare style, framing and mood. Your choices personalize your recommendations.",
		"自动参考自选人像 · 保留竖图":                "Match examples, keep portraits",
		"与样本风格契合度 %d/100":                "Example style match %d/100",
		"疑似水印、证件或文档":                     "Possible watermark, ID or document",
		"没有发现明确的人像线索":                    "No portrait signals",
		"与个人审美反馈不符":                      "Outside your preferences",
		"竖图可虚化填充":                        "Blur fill available",
		"更换样本":                           "Examples",
		"用首目录":                           "First folder",
		"样本":                             "Examples",
		"本机已准备 %d 份特征 · 甄选时核对样本":         "Prepared %d local features · rechecked on selection",
		"首次人像甄选时自动提取样本":                  "Learns examples on first portrait selection",
		"人像样本 %d 张 · %d 组风格 · 复用 %d 张":   "%d portraits · %d styles · %d cached",
		"本月暂无新的偏好反馈":                     "No feedback this month",
		"    ·    %s 较上月 %+d":            "    ·    %s vs last month %+d",
		"推荐比例 · 合计 100%":                 "Mix · total 100%",
		"偏好 %":                           "Taste %",
		"相似 %":                           "Similar %",
		"全新 %":                           "New %",
		"请填写整数比例。":                       "Enter whole percentages.",
		"三项比例请填写 0 到 100 的整数，合计应为 100。":  "Enter whole numbers between 0 and 100 adding up to 100.",
		"已保存探索比例。":                       "Mix saved.",
		"拾景 · 敏感图片复核":                    "WallpaperFlow · Sensitive content review",
		"敏感图片复核":                         "Sensitive content review",
		"所有风险线索":                         "All signals",
		"证件":                             "Identity",
		"银行卡":                            "Payment cards",
		"票据":                             "Receipts",
		"聊天截图":                           "Chat captures",
		"工作文档":                           "Work documents",
		"二维码":                            "QR codes",
		"家庭与私人生活":                        "Family and personal",
		"含 GPS 位置":                       "GPS metadata",
		"本地扫描":                           "Local scan",
		"取消扫描":                           "Stop scan",
		"重新扫描":                           "Scan again",
		"预览所选":                           "Preview",
		"排除误报":                           "False positive",
		"移入私密相册":                         "Add to private album",
		"重审误报":                           "Reset reviews",
		"启用 Windows 本地 OCR":              "Use Windows local OCR",
		"仅显示线索，未命中不代表没有风险。":              "Signals only. A scan can miss sensitive images.",
		"本地扫描中…":                         "Scanning locally…",
		"扫描 %d 张，待复核 %d 张":               "Checked %d, review %d",
		" · OCR 不可用":                     " · OCR unavailable",
		" · OCR 跳过 %d 张":                 " · OCR skipped %d",
		"已检查 %d 张…":                      "Checked %d…",
		"清除误报标记并重新扫描？":                   "Clear false positives and scan again?",
		"将所选图片加入私密相册？":                   "Add this photo to your private album?",
		"将相同内容标为误报并允许甄选？":                "Mark matching content as safe for selection?",
		"不自动展示原图":                        "Preview hidden",
		"仅在本机检查。结果可能有误，原图不会自动移动。关闭窗口将停止检测。": "On this PC only. Results may be wrong. Originals stay in place. Close to stop.",

		"AI 甄选":        "AI picks",
		"AI 模型":        "AI model",
		"常规评分":         "Standard scores",
		"AI 综合评分":      "AI scores",
		"AI · A 级及以上":  "AI · A and above",
		"AI · S 级及以上":  "AI · S and above",
		"AI · S+ 级":    "AI · S+",
		"AI · 前 1%":    "AI · Top 1%",
		"AI · 前 100 张": "AI · Top 100",
		"AI 综合分低于门槛":   "AI score below threshold",
		"超出本次精选名额":     "Outside the selected top results",
		"请先在“AI 模型”安装本地 CLIP。": "Install CLIP under AI model first.",
		"AI 候选记录不完整，请重新运行。":    "Incomplete AI result. Run again.",
		"AI 美学":          "Aesthetics",
		"技术质量":           "Technical",
		"纯净度":            "Clarity",
		"个人偏好":           "Preference",
		"技术分使用基础规则":      "Technical score from local rules",
		"技术分含 NIMA":      "Technical score includes NIMA",
		"仅在本机评分":         "On-device scoring",
		"无需安装模型":         "No model required",
		"本地评分 · 先按最低分筛选": "Minimum score applies first",
		"请先安装 CLIP 模型":   "Install CLIP first",
		"甄选结果":           "Selected",
		"已保存虚拟相册":        "Virtual album saved",
		"将本次入选的全部图片保存为虚拟相册？图库外的图片绑定目录后可见。": "Save all selected photos as a virtual album? To see photos outside your library, add their folders first.",
		"本次任务没有可加入相册的图片。":                  "No selected photos to save.",
		"保存虚拟相册": "Save as album",

		"新增 %d  ·  待复核 %d  ·  失败 %d。打开任务中心查看明细。": "Added %d · Review %d · Failed %d. Open Tasks for details.",
		"请先选中历史记录。": "Select a previous task first.",
		"没有失败文件。若整个任务未能启动，请点“再次运行”。":                         "No failed files. If the task could not start, choose Rerun.",
		"请选择已结束的任务记录。":                                       "Select a finished task.",
		"仍有任务需要此报告。":                                         "Another task still needs this report.",
		"删除所选任务和报告？已复制的图片和增量缓存将保留。":                          "Remove this task and its report? Copies and cached results will be kept.",
		"选择要分析的文件夹":                                          "Choose a folder to analyze",
		"请在模板列表右侧填写名称。":                                      "Enter a name next to the preset list.",
		"请等待甄选任务结束再复核。":                                      "Wait for curation to finish before reviewing.",
		"复制本次任务全部 %d 张待复核图片到 %s？":                            "Copy all %d images awaiting review to %s?",
		"请填写最低分。":                                            "Enter a minimum score.",
		"请填写%s权重。":                                           "Enter a weight for %s.",
		"%s · %s   %d / %d    新增 %d   复用 %d   重复 %d   失败 %d": "%s · %s  %d/%d   New %d   Reused %d   Dupes %d   Failed %d",
		"待复核 %d   未入选 %d    %s":                              "Review %d   Rejected %d    %s",
		"预计剩余 %s   %s":                                       "ETA %s   %s",
		"请先在队列中选择记录。":                                        "Select a task in the queue.",
		"%s  %d 分":                                           "%s  %d/100",
		"%d / %d   共 %d 项":                                   "%d / %d   %d total",
		"副本":                                                 "Copy",
		"优选":                                                 "Best match",
		"请等待任务结束再导出完整报告。":                                    "Wait for the task to finish before exporting the full report.",
		"请指定 JSON 文件。":                                       "Select a JSON file.",
		"请将报告保存到程序数据目录之外。":                                   "Save the report outside the application data folder.",
		"正在处理上一份报告，请稍候。":                                     "Please wait until the current report is finished.",
		"请选择已结束的任务。":                                         "Select a finished task.",
		"正在后台处理报告…":                                          "Processing report…",
		"报告处理失败":                                             "Report error",
		"报告已导出":                                              "Report exported",
		"已清理任务记录":                                            "Task removed",
		"任务明细排序异常":                                           "Report data is out of order.",
		"任务中心未启动":                                            "The task manager is unavailable.",
		"请核对来源目录、甄选档位和评分权重。":                                 "Check the folder, screening mode and weights.",
		"请先保存壁纸目录。":                                          "Save a wallpaper folder first.",
		"未知任务类型。":                                            "Unknown task type.",
		"任务记录损坏，已停用自动处理。":                                    "Task history is damaged. Automatic processing is off. ",
		"请先选中任务。":                                            "Select a task first.",
		"运行中可暂停或取消。":                                         "Pause or cancel the running task first.",
		"只可暂停排队或进行中的任务。":                                     "Only queued or running tasks can be paused.",
		"请选择已暂停任务。":                                          "Select a paused task.",
		"该任务已经结束。":                                           "This task has already ended.",
		"只可提前排队中的任务。":                                        "Only queued tasks can be moved up.",
		"未知操作。":                                              "Unknown action.",
		"任务中心不可用。":                                           "Tasks unavailable. ",
		"%d 项待处理":                                            "Pending tasks: %d",
		"监听 %d 个目录":                                          "Folders watched: %d",
		"%s%s，新增 %d，待复核 %d，失败 %d":                            "%s · %s  +%d  Review %d  Failed %d",
		"不是普通文件":                                             "Not a regular file",
		"预览后文件已变化，请重新分析":                                     "File changed since preview. Run analysis again.",
		"分析期间文件发生变化":                                         "File changed during analysis.",
		"来源目录不可用":                                            "Source folder unavailable.",
		"请从甄选目录以外选图":                                         "Choose a folder outside the curation output.",
		"甄选目录无效或为链接":                                         "The output folder is invalid or a link.",
		"该记录没有可处理的文件":                                        "This record has no files to process.",
		"细节少或模糊":                                             "Low detail or blur",
		"左侧纹理密集":                                             "Busy left edge",
		"疑似密集文字或边缘水印":                                        "Possible text or watermark",
		"肤色区域靠边，留意人物裁剪":                                      "Skin tones near edge, check cropping",
		"已保存的第一目录有变动，请确认新的复制位置后再开始。":           "The first saved folder changed. Check the new destination before starting.",
		"点击“后台运行”隐藏窗口，可从主窗口或托盘查看进度。关闭窗口会停止甄选。": "Choose Background to hide this window. Closing it stops the task.",
		"已登记 %d 张现有图片":                                     "Found %d existing images",
		"%s  ·  检查 %d 张  ·  新增 %d 张  ·  跳过重复 %d 张":         "%s  ·  Checked %d  ·  New %d  ·  Duplicates %d",
		"尺寸或比例不符 %d   ·   近纯色 %d   ·   已排除 %d   ·   失败 %d": "Poor fit %d  ·  Flat %d  ·  Excluded %d  ·  Failed %d",
		"可从主窗口或托盘查看后台进度。关闭此窗口会停止甄选。":                       "Check progress in the app or tray. Closing this window stops the task.",
		"请先开始甄选，程序会自动创建甄选目录。":                              "Start curation to create the output folder.",
		"无法打开甄选目录。":                                        "Cannot open the output folder.",
		"当前图库未包含此目录，请通过“打开甄选目录”查看。":                        "This folder is outside the current library. Choose Open folder.",
		"%s  ·  %d / %d   ·  新增 %d   ·  复用 %d   ·  重复 %d":  "%s  ·  %d/%d  ·  New %d  ·  Reused %d  ·  Dupes %d",
		"未入选 %d   ·   失败 %d\r\n%s":                         "Rejected %d  ·  Failed %d\r\n%s",
		"核对已有副本失败：":                                        "Copy verification failed. ",
		"复制期间原图发生变化":                                       "Source changed while copying.",
		"保存副本失败：":                                          "Could not save the copy. ",
		"请指定完整的来源路径并先保存壁纸目录。":                              "Enter the full source path and save a wallpaper folder first.",
		"来源必须是文件夹。":                                        "The source must be a folder.",
		"无法访问第一个壁纸目录：":                                     "First wallpaper folder unavailable. ",
		"甄选路径已被文件或链接占用，请检查目标目录。":                           "The output path points to a file or link. Check the destination.",
		"请选择甄选目录以外的来源文件夹。":                                 "Choose a source outside the output folder.",
		"检查已有副本失败：":                                        "Could not check existing copies. ",
		"无法打开文件夹选择器。":                                      "Unable to open the folder picker.",
		"无法读取所选路径。":                                        "Unable to read the selected path.",
		"动态桌面设置读取失败。":                                      "Cannot read live desktop settings.",
		"等待所选显示器重新连接":                                      "Waiting for the selected display to reconnect",
		"已自动暂停 · %s":                                       "Paused automatically · %s",
		"运行中 · %d 块屏幕":                                     "Running · Displays: %d",
		"显示器 %d    %d × %d":                                "Display %d    %d × %d",
		"没有可用的扩展屏幕。":                                       "No extended displays available.",
		"无法连接系统桌面图层，已保留静态壁纸。":                              "Desktop layer unavailable. Static wallpaper retained.",
		"视频中没有有效帧。":                                        "No valid video frames.",
		"系统媒体组件不可用：":                                       "Media components unavailable. ",
		"视频尺寸过大，请选用不超过 4K 级别的视频。":                          "Video too large. Try 4K or smaller.",
		"视频像素布局无效。":                                        "Unsupported video pixel format.",
		"视频帧长度不足。":                                         "Incomplete video frame.",
		"未读到可播放的视频帧。":                                      "No playable frame found.",
		"视频循环定位":                                           "Video seek",
		"初始化媒体组件":                                          "Media initialization",
		"设置视频格式":                                           "Video format selection",
		"创建视频属性":                                           "Video attributes",
		"开启颜色转换":                                           "Color conversion",
		"系统无法打开此视频":                                        "Video open",
		"创建视频格式":                                           "Video format setup",
		"选择视频轨道":                                           "Video track selection",
		"读取视频格式":                                           "Video format detection",
		"读取视频尺寸":                                           "Video dimension detection",
		"解码视频":                                             "Video decoding",
		"获取视频帧":                                            "Frame retrieval",
		"读取视频帧":                                            "Frame read",
		"%s失败 (%s)":                                        "%s failed (%s)",
		"解码图片":                                             "Image decoding",
		"缩放图片":                                             "Image scaling",
		"旋转图片":                                             "Image rotation",
		"创建画布":                                             "Canvas setup",
		"打开画布":                                             "Canvas access",
		"初始化色彩":                                            "Color initialization",
		"调整亮度":                                             "Brightness adjustment",
		"访问像素":                                             "Pixel access",
		"释放像素":                                             "Pixel unlock",
		"图片尺寸无效或过大 (%d × %d)":                              "Invalid or oversized image (%d × %d)",
		"拾景 · %s%s":                                        "WallpaperFlow · %s · %s",
		"一二三四五六日":                                          "MTWTFSS",
	} {
		if _, ok := english[zh]; !ok {
			english[zh] = en
		}
	}
}

// Only localize known application messages. OS errors may embed arbitrary
// names, and saved paths, tags, template names and decisions must stay intact.
func localizedJobMessage(s string) string {
	if appearance.Language == 0 || s == "" {
		return s
	}
	if _, ok := english[s]; ok {
		return tr(s)
	}
	for _, prefix := range []string{"核对已有副本失败：", "保存副本失败：", "检查已有副本失败：", "无法访问第一个壁纸目录：", "系统媒体组件不可用：", "任务记录损坏，已停用自动处理。", "任务中心不可用。"} {
		if detail, ok := strings.CutPrefix(s, prefix); ok {
			return tr(prefix) + detail
		}
	}
	if op, code, ok := strings.Cut(s, "失败 ("); ok && strings.HasSuffix(code, ")") {
		if _, known := english[op]; known {
			return fmt.Sprintf(tr("%s失败 (%s)"), tr(op), strings.TrimSuffix(code, ")"))
		}
	}
	if strings.HasPrefix(s, "图片尺寸无效或过大 (") {
		var w, h int
		if n, err := fmt.Sscanf(s, "图片尺寸无效或过大 (%d × %d)", &w, &h); err == nil && n == 2 {
			return fmt.Sprintf(tr("图片尺寸无效或过大 (%d × %d)"), w, h)
		}
	}
	return s
}
func localizedJobNotes(notes string) string {
	if appearance.Language == 0 || notes == "" {
		return notes
	}
	parts := strings.Split(notes, "、")
	for i, s := range parts {
		parts[i] = localizedJobMessage(s)
	}
	sep := "、"
	if appearance.Language == 2 {
		sep = ", "
	}
	return strings.Join(parts, sep)
}
func localizedJobNotice(s string) string {
	if appearance.Language == 0 || s == "" {
		return s
	}
	if detail, ok := strings.CutPrefix(s, "报告处理失败 · "); ok {
		return tr("报告处理失败") + " · " + localizedJobMessage(detail)
	}
	for _, kind := range []string{jobCuration, jobQuality, jobDuplicates} {
		rest, ok := strings.CutPrefix(s, kind)
		if !ok {
			continue
		}
		state, counts, ok := strings.Cut(rest, "，")
		if !ok {
			break
		}
		var copied, review, failed int
		if n, err := fmt.Sscanf(counts, "新增 %d，待复核 %d，失败 %d", &copied, &review, &failed); err == nil && n == 3 {
			return fmt.Sprintf(tr("%s%s，新增 %d，待复核 %d，失败 %d"), tr(kind), tr(state), copied, review, failed)
		}
	}
	return localizedJobMessage(s)
}
func localizedMediaStatus(msg string) string {
	if appearance.Language == 0 {
		return msg
	}
	if reason, ok := strings.CutPrefix(msg, "已自动暂停 · "); ok {
		return fmt.Sprintf(tr("已自动暂停 · %s"), localizedJobMessage(reason))
	}
	if strings.HasPrefix(msg, "运行中 · ") {
		var displays int
		if n, err := fmt.Sscanf(msg, "运行中 · %d 块屏幕", &displays); err == nil && n == 1 {
			return fmt.Sprintf(tr("运行中 · %d 块屏幕"), displays)
		}
	}
	return localizedJobMessage(msg)
}
func mediaDateLabel(now time.Time) string {
	if appearance.Language == 2 {
		return now.Format("Mon, Jan 2, 2006")
	}
	return fmt.Sprintf("%s  星期%s", now.Format("2006 年 1 月 2 日"), string([]rune("日一二三四五六")[now.Weekday()]))
}
