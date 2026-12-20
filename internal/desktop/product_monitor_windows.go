package desktop

import (
	"fmt"
	"strings"
	"time"
)

// Only the active resource tab samples the process. A fixed-size history
// avoids a resident sampler and keeps all readings out of persistent storage.
type resourceMonitor struct {
	history     [18]usageSample
	count       int
	ai, catalog progressClock
}
type progressClock struct {
	kind            string
	done, total     int
	changed         time.Time
	speed           float64
	paused, running bool
}

func (p *progressClock) sample(now time.Time, kind string, done, total int, running, paused bool) {
	done = min(max(0, done), max(0, total))
	prev := *p
	*p = progressClock{kind: kind, done: done, total: total, running: running, paused: paused, changed: now}
	dt := now.Sub(prev.changed).Seconds()
	if paused || !running || prev.paused || !prev.running || kind != prev.kind || total != prev.total || done < prev.done || dt <= 0 || dt > 45 {
		return
	}
	p.speed = prev.speed
	if done == prev.done {
		p.changed = prev.changed
		return
	}
	rate := float64(done-prev.done) / dt
	if prev.speed > 0 {
		rate = .70*prev.speed + .30*rate
	}
	p.speed = rate
}
func (p progressClock) status() string {
	if p.paused {
		return tr("已暂停")
	}
	if p.total > 0 && p.done == p.total {
		return tr("已完成")
	}
	if !p.running {
		return tr("已休眠")
	}
	if p.speed <= 0 || p.total <= p.done {
		return tr("估算中…")
	}
	seconds := max(1, int(float64(p.total-p.done)/p.speed+0.5))
	if seconds >= 3600 {
		return fmt.Sprintf(tr("约 %d 小时 %d 分"), seconds/3600, seconds/60%60)
	}
	return fmt.Sprintf(tr("约 %02d:%02d"), seconds/60, seconds%60)
}
func (m *resourceMonitor) update(now time.Time, s usageSample) {
	copy(m.history[:], m.history[1:])
	m.history[len(m.history)-1] = s
	m.count = min(m.count+1, len(m.history))
	state := aiStatus()
	waiting := state.Paused || state.Running && (strings.Contains(state.Message, "暂停") || strings.Contains(state.Message, "等待电脑"))
	if w := jobs.worker; !state.Running && w != nil && w.want == "" {
		if j := jobs.find(w.id); j != nil && j.Spec.aiEnabled() {
			m.ai.sample(now, "AI 甄选", j.Stats.Scanned, j.Stats.Total, true, strings.Contains(j.Stats.Message, "暂停") || strings.Contains(j.Stats.Message, "等待电脑"))
		} else {
			m.ai.sample(now, "本地 AI", state.Done, state.Total, false, waiting)
		}
	} else {
		m.ai.sample(now, "本地 AI", state.Done, state.Total, state.Running, waiting)
	}
	d, n, paused := catalogTaskStatus()
	m.catalog.sample(now, "图库索引", d, n, n > d, paused)
}
func (m *resourceMonitor) draw(dc uintptr, text func(string, int32, int32, int32, uintptr, uintptr)) {
	for i := 0; i < 4; i++ {
		x := int32(22 + i*181)
		box(dc, rect{x, 72, x + 172, 170}, white, studioLine, 14)
		if i < 2 {
			v := m.history[len(m.history)-1]
			k, value := "CPU", fmt.Sprintf("%.2f%%", v.cpu)
			if m.count < 2 {
				value = tr("采样中")
			}
			if i == 1 {
				k, value = "内存", mib(int64(v.memory))
				if v.memory == 0 {
					value = tr("不可用")
				}
			}
			text(k, x+14, 74, 144, smallFont, muted)
			text(value, x+14, 99, 146, boldFont, teal)
			peak := 1.0
			for _, s := range m.history {
				if i == 0 {
					peak = max(peak, s.cpu)
				} else {
					peak = max(peak, float64(s.memory))
				}
			}
			for j, s := range m.history {
				v := s.cpu
				if i == 1 {
					v = float64(s.memory)
				}
				left := x + 14 + int32(j*8)
				col := uintptr(teal)
				if j < len(m.history)-m.count {
					col = studioLine
				}
				box(dc, rect{left, 159 - max(2, int32(v*23/peak)), left + 5, 159}, col, col, 2)
			}
			continue
		}
		p := m.ai
		if i == 3 {
			p = m.catalog
		}
		title := tr(p.kind)
		if p.total > 0 {
			title += fmt.Sprintf("  %.0f%%", 100*float64(p.done)/float64(p.total))
		}
		text(title, x+14, 74, 147, smallFont, muted)
		value := fmt.Sprintf("%d / %d", p.done, p.total)
		if p.total == 0 {
			value = "—"
		}
		f := uintptr(boldFont)
		if len(value) > 12 {
			f = font
		}
		text(value, x+14, 99, 148, f, teal)
		text(p.status(), x+14, 122, 148, smallFont, muted)
		box(dc, rect{x + 14, 154, x + 158, 159}, studioLine, studioLine, 3)
		if p.done > 0 {
			box(dc, rect{x + 14, 154, x + 14 + max(3, int32(144*float64(p.done)/float64(p.total))), 159}, teal, teal, 3)
		}
	}
}
func init() {
	english["AI 甄选"] = "AI picks"
	english["估算中…"] = "Estimating…"
	english["约 %02d:%02d"] = "ETA %02d:%02d"
	english["约 %d 小时 %d 分"] = "ETA %dh %dm"
	english["检查并修复"] = "Check & repair"
	english["索引尚未检查"] = "Indexes not yet checked"
	english["正在检查数据库…"] = "Checking databases…"
	english["未发现本地索引"] = "No local indexes yet"
	english["%d 个数据库正常"] = "Healthy databases: %d"
	english["备份后已修复 %d 项"] = "Backed up and repaired %d items"
	english["检查异常，已保留原库"] = "Issue detected, database preserved"
	english["本机索引检查"] = "Local index check"
	english["检查图库、AI 特征和甄选数据库？仅修复可重建的缓存和索引，先备份到本机 IndexRecovery。原图、评分和偏好保持不变。"] = "Check the catalog, AI features and curation databases? Rebuildable indexes and caches are backed up to IndexRecovery before repair. Photos, ratings and preferences stay intact."
}
