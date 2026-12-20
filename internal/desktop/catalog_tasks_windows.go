package desktop

import "time"

const catVersion = 2

func catalogStats() (total, curated int) {
	c := catalogLive.Load()
	if c == nil {
		return 0, 0
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.paths), c.curated[catKey(curatedDir(current.Directories))]
}

func catalogTaskStatus() (done, total int, paused bool) {
	c := catalogLive.Load()
	if c == nil {
		return
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.indexed, c.total, c.paused.Load()
}
func catalogPause(paused bool) {
	if c := catalogLive.Load(); c != nil {
		c.paused.Store(paused)
	}
}
func catalogThrottle(ms int) {
	if c := catalogLive.Load(); c != nil {
		c.throttle.Store(int32(min(5000, max(ms, 0))))
	}
}
func catalogCancel() {
	if c := catalogLive.Load(); c != nil {
		c.canceled.Store(true)
		c.generation.Add(1)
		c.paused.Store(false)
		c.mu.Lock()
		c.progress = "索引已取消，点重新扫描可恢复"
		c.mu.Unlock()
	}
}
func (c *localCatalog) waitIndex(gen uint64, throttle bool) bool {
	if c.changed(gen) {
		return false
	}
	var delay time.Duration
	if throttle {
		delay = time.Duration(max(c.throttle.Load(), [3]int32{0, 45, 180}[productLimit()])) * time.Millisecond
	}
	for c.paused.Load() || delay > 0 {
		wait := min(delay, 100*time.Millisecond)
		if c.paused.Load() {
			wait = 100 * time.Millisecond
		} else {
			delay -= wait
		}
		select {
		case <-c.stop:
			return false
		case <-time.After(wait):
		}
		if c.changed(gen) {
			return false
		}
	}
	return true
}
