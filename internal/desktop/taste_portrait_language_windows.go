package desktop

func init() {
	for zh, en := range map[string]string{
		"%.0f%%  ·  %d 张": "%.0f%%  ·  %d",
		"私人审美":            "Personal taste", "拾景 · 私人审美": "WallpaperFlow · Personal taste", "审美探索": "Taste discovery",
		"依据喜欢与图库的分布差异，交替展示偏好、探索和新增作品": "Mix familiar, uncommon and recent photos by comparing likes with your library.",
		"分析喜欢的": "Analyze likes", "分析全库": "Analyze all", "暂停分析": "Pause", "继续分析": "Resume", "查看样片": "Examples", "查看建议样片": "Browse suggestion", "应用审美探索": "Use taste discovery",
		"请先完成轮换设置。": "Set up rotation first.", "请填写 0 至 100 的整数。": "Enter a whole number between 0 and 100.",
		"已应用偏好 %d%% 与探索 %d%%。下一张生效，保留当前来源。":       "Next change uses %d%% familiar and %d%% discovery. Source kept.",
		"样本不足，暂无可浏览的作品。":                          "Not enough examples to browse.",
		"喜欢 %d   ·   已分析 %d / 可分析 %d   ·   按内容去重": "%d liked   ·   %d / %d unique photos analyzed",
		"仅本机分析，可关闭窗口继续":                           "Local only. Analysis continues after closing this panel.",
		"已处理 %d / %d   ·   失败 %d":                 "Processed %d / %d   ·   Failed %d",
		"喜欢占比":                                    "Likes", "图库占比": "Library", "90 天变化": "90-day shift",
		"暂无可用记录": "No records yet", "先分析全库。缺失的参数或标签不计入该项。": "Analyze all first. Missing records are omitted.",
		"样本 %d / %d   ·   近两期 %d / %d": "%d / %d   ·   Recent / prior  %d / %d",
		"偏好与探索":                        "Taste and discovery", "相对偏好": "More common in likes", "建议尝试": "Explore next", "对照样本不足或分布相近": "Similar or too few samples",
		"探索比例 %": "Discovery %", "开启后接管现有轮换策略": "Replaces current rotation", "轮换中   ·   探索 %d%%": "Active   ·   Discover %d%%",
		"喜欢包含收藏或个人评分 ≥ 90 的照片。图库仅统计已分析照片，各列显示占比和张数。":    "Likes are favorites or your ratings ≥ 90. Columns give percentages and counts among analyzed photos.",
		"按入库日对比最近和此前各 90 天的喜欢占比，变化单位为百分点。每期不足 3 张显示横线。": "Change in share of likes by import date, last vs prior 90 days, in percentage points. At least 3 likes per period.",
		"探索优先展示优质、少见的风格。仅视觉偏好影响排序，器材信息用于学习。":            "Discovery prioritizes quality and less familiar looks. Gear never influences sorting.",
		"先分析至少 3 张喜欢和 3 张其他照片。样本不足时按原有偏好和画质排序。":         "Analyze 3 likes and 3 other shots. Until then, existing preferences and quality guide the order.",
		"摄影数据库不可用，请检查本地存储":                              "Photo database unavailable. Check local storage.", "没有可分析的照片，请等待图库索引或添加收藏": "Wait for indexing or add favorites.",
		"构图": "Composition", "光线": "Light", "色调": "Palette", "题材": "Subject", "焦距": "Focal length", "光圈": "Aperture", "机身": "Camera", "镜头": "Lens", "快门": "Shutter", "景别": "Framing", "环境": "Setting", "风格": "Style",
		"三分法": "Rule of thirds", "中心构图": "Centered", "留白构图": "Negative space", "偏置构图": "Off-center", "多重重心": "Multiple anchors", "对称构图": "Symmetry", "亮度均衡": "Balanced", "右侧较亮": "Brighter right", "左侧较亮": "Brighter left", "上方较亮": "Brighter top", "下方较亮": "Brighter bottom",
		"中性": "Neutral", "冷调": "Cool", "暖调": "Warm", "中间调": "Mid-key", "暗调": "Low-key", "明调": "High-key", "街头纪实": "Street", "自然风光": "Landscape", "城市建筑": "Architecture", "夜色暮光": "Dusk", "花卉微距": "Macro", "静物美食": "Still life",
	} {
		if _, ok := english[zh]; !ok {
			english[zh] = en
		}
	}
}
