package desktop

import (
	"encoding/hex"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestVisionLocalScene(t *testing.T) {
	deskSession(t)
	file := filepath.Join(t.TempDir(), "local.tiff")
	// A minimal little-endian TIFF with one focal-length rational, 85/1.
	raw, err := hex.DecodeString("49492a000800000001000a920500010000001a000000000000005500000001000000")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	marks := &aiMarks{}
	tags := visionIndex(file, image.NewRGBA(image.Rect(0, 0, 128, 64)), marks)
	if !marks.SceneIndexed || marks.Focal != 85 || !slices.Contains(tags, "亮度均衡") {
		t.Fatal(marks, tags)
	}
	row := catalogRow{AI: marks, CatalogItem: CatalogItem{AutoTags: []string{"白衣", "草原", "人像"}, Tags: []string{"逆光"}}}
	now := time.Now()
	for _, text := range []string{"找出使用85mm镜头拍摄的逆光人像", "找出所有穿白色衣服、在草地上拍摄的人像", "我喜欢但半年没有展示过的照片"} {
		q := aiParseSearch(text, now)
		if !q.dynamic() || !q.filter(&row, true, 88, 92, now) {
			t.Fatal(text, q)
		}
	}
	if aiParseSearch("类似当前壁纸", now).dynamic() {
		t.Fatal("cannot persist rank-only search")
	}
	q := aiParseSearch("我喜欢但半年没有展示过的照片", now)
	row.LastPlayed = now.AddDate(0, -5, 0).Unix()
	if q.filter(&row, true, 88, 92, now) {
		t.Fatal("recently displayed")
	}
	row.LastPlayed = now.AddDate(0, -7, 0).Unix()
	if !q.filter(&row, true, 88, 92, now) {
		t.Fatal("older than six months")
	}
	row.AI.Focal = 0
	if aiParseSearch("85mm 人像", now).filter(&row, true, 88, 92, now) {
		t.Fatal("guessed missing EXIF")
	}
	first := aiLabels()[0]
	var vec [512]int8
	copy(vec[:], aiQuantize(first.unit[:]))
	if !strings.Contains(tagEvidence([]string{first.label}, vec), "强") || strings.Contains(tagEvidence([]string{"私人标签"}, vec), "强") {
		t.Fatal("misleading evidence")
	}
	if !strings.Contains(sceneDescription(aiCard{Tags: []string{"人像", "三分法", "左侧较亮"}}), "三分法") {
		t.Fatal("missing composition")
	}
}

func TestVisionIndexedSearch100k(t *testing.T) {
	now := time.Now()
	q := aiParseSearch("85mm 逆光人像", now)
	rows := make([]catalogRow, 100000)
	var lenses = [2]aiMarks{{Focal: 85}, {Focal: 50}}
	tags := []string{"逆光", "人像"}
	for i := range rows {
		rows[i].AI = &lenses[i%2]
		if i%3 != 0 {
			rows[i].AutoTags = tags
		}
	}
	start := time.Now()
	hits := 0
	for i := range rows {
		if q.filter(&rows[i], false, 80, 80, now) {
			hits++
		}
	}
	if hits != 33333 {
		t.Fatalf("got %d matches", hits)
	}
	t.Logf("100k in-memory indexed rows, filter only: %v", time.Since(start))
}

func TestVisionModelChoiceIntegration(t *testing.T) {
	deskSession(t)
	aiRuntimeStart()
	defer aiRuntimeStop()
	if visionMode() != 0 || setVisionMode(-1) == nil || setVisionMode(3) == nil {
		t.Fatal("unexpected option")
	}
	if err := setVisionMode(2); err != nil {
		t.Fatal(err)
	}
	var settings aiSettings
	if err := readJSON("ai-settings.json", &settings); err != nil || settings.IndexMode != 2 || !settings.Economy {
		t.Fatal("model choice not persisted", err)
	}
}
