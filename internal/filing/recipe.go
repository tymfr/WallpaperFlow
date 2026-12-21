// Package filing describes local, declarative export plugins. A rule can
// only assign a folder name, never a path, expression or executable.
package filing

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type Rule struct {
	Folder     string   `json:"folder"`
	Tags       []string `json:"anyTag,omitempty"`
	MinQuality int      `json:"quality,omitempty"`
	Width      int      `json:"minWidth,omitempty"`
	Shape      string   `json:"shape,omitempty"`
}
type Plugin struct {
	Version int    `json:"version"`
	Name    string `json:"name"`
	Rules   []Rule `json:"rules"`
}
type Item struct {
	Tags, Auto             []string
	Width, Height, Quality int
	Theme, Style, Date     string
	Modified               int64
}

var ErrFormat = errors.New("invalid filing plugin")

func label(s string) bool {
	if s == "" || s != strings.TrimSpace(s) || strings.HasSuffix(s, ".") || strings.ContainsAny(s, "<>:\"/\\|?*") || len([]rune(s)) > 48 || !filepath.IsLocal(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	return true
}
func Parse(raw []byte) (Plugin, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	var p Plugin
	if len(raw) > 32768 || d.Decode(&p) != nil || d.Decode(new(any)) != io.EOF || p.Version != 1 || !label(p.Name) || len(p.Rules) < 1 || len(p.Rules) > 32 {
		return Plugin{}, ErrFormat
	}
	for _, r := range p.Rules {
		if !label(r.Folder) || len(r.Tags) > 20 || r.MinQuality < 0 || r.MinQuality > 100 || r.Width < 0 || r.Width > 100000 || r.Shape != "" && r.Shape != "wide" && r.Shape != "tall" && r.Shape != "square" {
			return Plugin{}, ErrFormat
		}
		for _, tag := range r.Tags {
			if !label(tag) {
				return Plugin{}, ErrFormat
			}
		}
	}
	return p, nil
}
func (p Plugin) Group(i Item) string {
	for _, r := range p.Rules {
		if i.Quality < r.MinQuality || i.Width < r.Width || r.Shape == "wide" && i.Width <= i.Height || r.Shape == "tall" && i.Width >= i.Height || r.Shape == "square" && i.Width != i.Height {
			continue
		}
		if len(r.Tags) == 0 {
			return r.Folder
		}
		for _, tag := range r.Tags {
			if strings.EqualFold(i.Theme, tag) || strings.EqualFold(i.Style, tag) {
				return r.Folder
			}
			for _, tags := range [][]string{i.Tags, i.Auto} {
				for _, name := range tags {
					if strings.EqualFold(name, tag) {
						return r.Folder
					}
				}
			}
		}
	}
	return ""
}
func Folder(mode int, p Plugin, i Item) string {
	var name string
	switch mode {
	case 0:
		if len(i.Date) >= 4 {
			if year, e := strconv.Atoi(i.Date[:4]); e == nil && year >= 1800 && year <= 9999 {
				return i.Date[:4]
			}
		}
		if i.Modified > 0 {
			return strconv.Itoa(time.Unix(i.Modified, 0).Year())
		}
	case 1:
		name = i.Theme
	case 2:
		name = i.Style
	case 3:
		return p.Group(i)
	}
	if label(name) {
		return name
	}
	return "未分类"
}
