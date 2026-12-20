package desktop

import (
	"context"
	"encoding/base64"
	"fmt"
	"math"
	"slices"
)

func clipPredict(v [512]float32) []string {
	best := -2.
	label := ""
	for _, prompt := range clipBank {
		weights, _ := base64.StdEncoding.DecodeString(prompt.vector)
		if len(weights) != len(v) {
			continue
		}
		var dot, norm float64
		for i, w := range weights {
			x := float64(int8(w))
			dot += x * float64(v[i])
			norm += x * x
		}
		score := dot / math.Sqrt(norm)
		if score > best {
			label = prompt.label
			best = score
		}
	}
	labels := []string{label}
	switch label {
	case "人像":
		labels = append(labels, "人物")
	case "海边", "雪景", "山川", "森林", "日落", "天空":
		labels = append(labels, "风景")
	case "夜景":
		labels = append(labels, "城市")
	}
	return labels
}
func clipStore(c *localCatalog, item CatalogItem, tags []string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	row := c.rows[catKey(item.Path)]
	if row == nil || c.db == nil || row.Broken || row.Thumb == "" || row.Thumb != item.Thumb {
		return fmt.Errorf("图片索引已变化，请刷新后重试。")
	}
	next := *row
	next.AutoTags = slices.Clone(tags)
	if err := c.db.save(&next); err != nil {
		return err
	}
	*row = next
	c.revision.Add(1)
	return nil
}
func clearClipTags(ctx context.Context) error {
	c := catalogLive.Load()
	if c == nil {
		return fmt.Errorf("图库未就绪。")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		return fmt.Errorf("图库已关闭。")
	}
	defer c.revision.Add(1)
	for _, row := range c.rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if len(row.AutoTags) == 0 && row.AI == nil {
			continue
		}
		next := *row
		next.AutoTags = nil
		next.AI = nil
		if err := c.db.save(&next); err != nil {
			return err
		}
		*row = next
	}
	return nil
}
func scanWithClip(ctx context.Context, path string, items []CatalogItem, progress func(string)) (string, error) {
	return scanWithClipFormats(ctx, path, items, progress, clipScanFormat, clipResultFormat)
}
func scanWithClipFormats(ctx context.Context, path string, items []CatalogItem, progress func(string), scanFormat, resultFormat string) (string, error) {
	return aiAnalyzeCatalog(ctx, path, items, nil, false, progress, scanFormat, resultFormat)
}
