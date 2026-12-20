package main

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// Handwritten public prompts only. No user image embeddings in the program.
//
//go:embed internal/art/style.bin
var styleBank string

type stylePrompt struct {
	axis, label string
	vector      [512]int8
}

var stylePrompts = sync.OnceValue(func() []stylePrompt {
	if fmt.Sprintf("%x", sha256.Sum256([]byte(styleBank))) != "72e9f9a38ed69248aa0de1ddfddc8423caefabb376359bc8640f2b0f5420d84b" {
		return nil
	}
	var out []stylePrompt
	for src := styleBank; src != ""; {
		var p stylePrompt
		p.axis, src, _ = strings.Cut(src, "|")
		p.label, src, _ = strings.Cut(src, "|")
		if len(src) < 512 {
			return nil
		}
		for j := range p.vector {
			p.vector[j] = int8(src[j])
		}
		src = src[512:]
		out = append(out, p)
	}
	return out
})

func styleGroup(axis string) string {
	switch axis {
	case "画面氛围":
		return "情绪氛围"
	case "摄影风格":
		return "艺术风格"
	}
	return "内容主体"
}
func styleCategories(m map[string][]string) {
	for _, p := range stylePrompts() {
		g := styleGroup(p.axis)
		if p.label != "" && !slices.Contains(m[g], p.label) {
			m[g] = append(m[g], p.label)
		}
	}
}

// Suppress ambiguous labels and compare against an unlabelled alternative.
// These are visual descriptions of the photograph, not personal traits.
func styleLabels(v [512]int8, labels []string, people uint8) []string {
	if people > 2 || people == 1 || !portraitTag(labels) || slices.Contains(labels, "合影") {
		return nil
	}
	var out []string
	prompts := stylePrompts()
	for len(prompts) > 0 {
		axis := prompts[0].axis
		top, next := -1., -1.
		best := ""
		for len(prompts) > 0 && prompts[0].axis == axis {
			p := prompts[0]
			prompts = prompts[1:]
			sim := aiSimilarity(v, p.vector)
			if sim > top {
				best, top, next = p.label, sim, top
			} else if sim > next {
				next = sim
			}
		}
		if best == "" || top < .195 || top-next < .009 {
			continue
		}
		if axis == "妆容" && (!slices.Contains(labels, "近景人像") || top < .22 || top-next < .015) {
			continue
		}
		out = append(out, best)
	}
	return out
}
func styleMerge(tags, more []string) []string {
	out := slices.Clone(tags)
	for _, t := range more {
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}
