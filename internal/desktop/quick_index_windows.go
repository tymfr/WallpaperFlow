package desktop

import (
	"context"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// Keep the searchable text for just the lifetime of Ctrl+K. No cache file,
// no thumbnail reads. Original metadata and privacy are rechecked at display.
type quickIndex struct{ current atomic.Pointer[quickSnapshot] }
type quickSnapshot struct {
	catalog  *localCatalog
	revision uint64
	entries  []quickEntry
}
type quickEntry struct{ key, text string }

func (q *quickIndex) find(ctx context.Context, c *localCatalog, words []string) []quickItem {
	if c == nil || len(words) == 0 || ctx.Err() != nil {
		return nil
	}
	c.mu.RLock()
	n := len(c.paths)
	rev := c.revision.Load()
	c.mu.RUnlock()
	if n < 4096 || productLowEffects() {
		return quickPhotos(ctx, c, words)
	}
	index := q.current.Load()
	if index == nil || index.catalog != c || index.revision != rev {
		// Short queries should not wait for the entire catalog. Publish only a
		// completed snapshot when a query needs to visit the whole library.
		result := make([]quickItem, 0, 16)
		index = &quickSnapshot{catalog: c, revision: rev, entries: make([]quickEntry, 0, min(n, 8192))}
		size := 0
		for start := 0; start < n; start += 256 {
			if ctx.Err() != nil {
				return nil
			}
			c.mu.RLock()
			if len(c.paths) != n || c.revision.Load() != rev {
				c.mu.RUnlock()
				return quickPhotos(ctx, c, words)
			}
			for _, k := range c.paths[start:min(n, start+256)] {
				r := c.rows[k]
				if r == nil || r.Broken || vaultHidden(r.Path) || sensitivePending(r.Digest) {
					continue
				}
				item, text := quickDocument(r)
				size += len(text) + 32
				if size <= 96<<20 {
					index.entries = append(index.entries, quickEntry{k, text})
				}
				if quickHas(text, words) {
					result = append(result, item)
					if len(result) == 100 {
						c.mu.RUnlock()
						return result
					}
				}
			}
			c.mu.RUnlock()
		}
		if size <= 96<<20 && ctx.Err() == nil && rev == c.revision.Load() {
			q.current.Store(index)
		}
		return result
	}
	var result []quickItem
	for n, entry := range index.entries {
		if n%512 == 0 && ctx.Err() != nil {
			return nil
		}
		if !quickHas(entry.text, words) {
			continue
		}
		c.mu.RLock()
		r := c.rows[entry.key]
		if r != nil && !r.Broken && !vaultHidden(r.Path) && !sensitivePending(r.Digest) {
			if item, text := quickDocument(r); quickHas(text, words) {
				result = append(result, item)
			}
		}
		c.mu.RUnlock()
		if len(result) == 100 {
			break
		}
	}
	if c.revision.Load() != rev {
		return quickPhotos(ctx, c, words)
	}
	return result
}
func quickHas(s string, words []string) bool {
	for _, word := range words {
		if !strings.Contains(s, word) {
			return false
		}
	}
	return true
}
func quickDocument(r *catalogRow) (quickItem, string) {
	name := filepath.Base(r.Path)
	parent := filepath.Base(filepath.Dir(r.Path))
	tags := strings.Join(r.Tags, " ") + " " + strings.Join(r.AutoTags, " ")
	return quickItem{kind: "图片", name: name, detail: parent + "    " + strings.TrimSpace(tags), path: r.Path}, strings.ToLower(name + " " + parent + " " + tags + " " + r.Category)
}
