package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	quickDesktop = 1
	quickShoot   = 2
)

func quickSpec(source, dest string, mode int, count string, ai bool) (jobSpec, error) {
	var n int
	if count = strings.TrimSpace(count); count != "" {
		var err error
		n, err = strconv.Atoi(count)
		if err != nil || n < 1 || n > 1000000 {
			return jobSpec{}, errors.New("请输入 1 到 1000000 之间的张数，或留空选择全部符合条件的照片。")
		}
	}
	s := jobSpec{Kind: jobCuration, Source: source, Destination: dest, QuickPick: mode, MaxPicks: n, Full: true, SkipFlat: true, Series: true, SeriesN: 1, Quality: qualityRules{Best: true, Weights: qualityDefaults}}
	purpose := 1
	if mode == quickShoot {
		purpose = 3
		s.Quality.Weights = [7]int{10, 35, 0, 20, 10, 25, 0}
	}
	if ai {
		s.AI = pickStudio
		s.Quality.Weights = pickPurposes[purpose].weights
	}
	return s, s.validate()
}

func shootingFolder(root string) (string, error) {
	if !privacyLocalPath(root) {
		return "", errLocalOnly
	}
	if err := os.Mkdir(root, 0755); err != nil && !os.IsExist(err) {
		return "", err
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("甄选目录不可用或为链接")
	}
	dir, err := os.MkdirTemp(root, "拍摄选片-"+time.Now().Format("20060102-150405")+"-")
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "甄选"), nil
}

func shootingIssue(r jobRecord) string {
	if r.Quality.Parts[1] < 43 {
		return "细节不足，疑似虚焦"
	}
	var tags []string
	if r.AI != nil {
		tags = r.AI.Tags
	}
	if row, ok := scoreRow(r.Source.Path); ok && row.Digest == r.Digest && row.Digest != "" {
		tags = append(tags[:len(tags):len(tags)], row.AutoTags...)
		tags = append(tags, row.Tags...)
		if row.AI != nil && row.AI.People > 0 {
			tags = append(tags, "人像")
		}
	}
	if issue := orgEyeIssue(r.Digest, tags); issue != "" {
		return issue
	}
	if portraitTag(tags) && !orgEyesAvailable(r.Digest) {
		return "无法确认人像睁眼"
	}
	return ""
}

func init() {
	english["留空则选出全部符合条件的照片"] = "Blank picks all matches"
	english["已选 %d 张  ·  新增 %d 张"] = "Selected %d · Added %d"
	for zh, en := range map[string]string{
		"按屏幕适配度和画质择优，结果追加到甄选目录。\r\n宽高达到屏幕的 %d%%，铺满后保留至少 %d%% 画面": "Rank by screen fit and quality. Picks go to the curated folder.\r\nAt least %d%% of screen dimensions, keeping %d%% after cropping.",
		"同景连拍择优，跳过疑似模糊和无法确认睁眼的人像。":                               "Best per burst. Skip soft shots and portraits without open-eye evidence.",
		"未安装 CLIP，未标记的人像可能漏检。":                                   "No CLIP. Untagged faces may be missed. ",
		"AI 识别人像可能漏检。": "AI may miss faces. ",
		"每次单独建文件夹。":    "New folder per run.",
		"想选多少张":        "Number of picks", "照片目录（含子文件夹）": "Photo folder (including subfolders)",
		"桌面精选": "Desktop picks", "拍摄选片": "Shoot selection", "更多工具 ▾": "More tools ▾",
		"输出位置  ·  只复制入选照片，保留原片":           "Output · Copy picks and keep originals",
		"自动合并重复和近似照片。合格照片不足时，只输出符合要求的照片。": "Duplicates and near matches are grouped. Only qualifying photos are copied.",
		"已选 %d / %d 张  ·  新增 %d 张":        "Selected %d / %d · Added %d",
		"合格照片不足，未用重复或未通过筛选的照片补齐。":         "Fewer eligible photos than requested. No duplicates added.",
		"点击「打开结果」查看照片。":                   "Choose Open results to see the photos.",
		"打开结果": "Open results",
	} {
		if _, ok := english[zh]; !ok {
			english[zh] = en
		}
	}
}
