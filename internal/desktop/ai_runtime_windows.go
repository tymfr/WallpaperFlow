package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

type aiState struct {
	Background                                                    bool
	Running, Paused, Auto, IdleOnly, Battery, Fullscreen, Economy bool
	Done, Total, Failed, Indexed                                  int
	Message                                                       string
}
type aiSettings struct {
	IndexMode                                    int `json:",omitempty"`
	Auto, IdleOnly, Battery, Fullscreen, Economy bool
	Resume, Paused                               bool
	Pair                                         int
	Play                                         string
	Affinity                                     map[string]int
	Revision                                     uint64
}

var aiService struct {
	sync.Mutex
	conf   aiSettings
	state  aiState
	cancel context.CancelFunc
	done   chan struct{}
	dirty  bool
}
var aiWaiting atomic.Int32
var aiPrivate atomic.Bool
var aiNewPhotos atomic.Bool
var aiLastCheck time.Time

func aiStatus() aiState {
	aiService.Lock()
	defer aiService.Unlock()
	s, c := aiService.state, aiService.conf
	s.Auto, s.IdleOnly, s.Battery, s.Fullscreen, s.Economy = c.Auto, c.IdleOnly, c.Battery, c.Fullscreen, c.Economy
	return s
}
func aiRuntimeStart() {
	portraitStart()
	sensitiveStart()
	tasteStart()
	loadAdaptive()
	dnaStart()
	c := aiSettings{Economy: true, Fullscreen: true, Battery: true}
	if err := readJSON("ai-settings.json", &c); err != nil {
		c = aiSettings{Economy: true, Fullscreen: true, Battery: true}
		loadWarning = "AI 设置读取失败，已暂停自动分析。"
	}
	if c.Pair < 0 || c.Pair >= len(studioPairs) {
		c.Pair = 0
	}
	if !slices.Contains([]string{"daily", "like", "explore"}, c.Play) {
		c.Play = ""
	}
	aiService.Lock()
	aiService.conf = c
	aiService.state = aiState{Paused: c.Paused}
	aiService.dirty = false
	aiService.Unlock()
	aiLastCheck = time.Time{}
	aiExclusions(prefs.Excluded)
	aiPrivate.Store(privateMode())
	aiNewPhotos.Store(true)
}
func aiWriteLocked() error {
	e := atomicJSON(dataPath("ai-settings.json"), aiService.conf)
	aiService.dirty = e != nil
	return e
}
func aiOptions(s aiState) error {
	aiService.Lock()
	defer aiService.Unlock()
	c := &aiService.conf
	old := *c
	c.Auto, c.IdleOnly, c.Battery, c.Fullscreen, c.Economy = s.Auto, s.IdleOnly, s.Battery, s.Fullscreen, s.Economy
	if e := aiWriteLocked(); e != nil {
		*c = old
		return e
	}
	if c.Auto && !old.Auto {
		aiNewPhotos.Store(true)
	}
	return nil
}
func aiRuntimeStop() {
	_ = portraitSave()
	portraitCurrent.Store(nil)
	portraitInvalidate()
	sensitiveFlags.Store(nil)
	defer tasteStop()
	defer dnaStop()
	aiService.Lock()
	cancel, done := aiService.cancel, aiService.done
	aiService.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
	aiService.Lock()
	if aiService.dirty {
		_ = aiWriteLocked()
	}
	aiService.conf = aiSettings{}
	aiService.state = aiState{}
	aiService.Unlock()
	aiPrivate.Store(false)
}
func aiPause(on bool) {
	aiService.Lock()
	defer aiService.Unlock()
	aiService.state.Paused = on
	aiService.conf.Paused = on
	aiService.dirty = true
	if !on {
		aiNewPhotos.Store(true)
	}
}
func aiCancel() {
	aiService.Lock()
	if aiService.cancel != nil {
		aiService.cancel()
	}
	aiService.conf.Resume = false
	aiService.conf.Paused = false
	aiService.state.Paused = false
	aiService.dirty = true
	aiNewPhotos.Store(false)
	aiService.Unlock()
}
func aiModelReady(kind string) bool {
	if kind == "clip" {
		st, e := os.Lstat(clipPath())
		return e == nil && st.Mode().IsRegular() && st.Size() == clipBytes
	}
	return (kind == "nima" || kind == "chinese") && aiKitReady(kind)
}

func aiPressureApplies(s aiState) bool {
	return s.Background || s.Fullscreen || activePressure.Load() == pressureMemory
}
func aiWaitReason(s aiState) string {
	if sceneSuspendAI() {
		return "场景已暂停分析"
	}
	if aiPrivate.Load() {
		return "安全模式下暂停分析"
	}
	if aiPressureApplies(s) {
		if reason := productBusyReason(); reason != "" {
			return reason
		}
	}
	if s.Battery {
		var b struct {
			Line, Flags, Percent, Saver byte
			Remaining, Max              uint32
		}
		ok, _, _ := kernel.NewProc("GetSystemPowerStatus").Call(uintptr(unsafe.Pointer(&b)))
		if ok != 0 && b.Line == 0 && b.Flags&128 == 0 {
			return "使用电池，已暂停"
		}
	}
	if s.IdleOnly {
		info := [2]uint32{8, 0}
		ok, _, _ := user.NewProc("GetLastInputInfo").Call(uintptr(unsafe.Pointer(&info[0])))
		now, _, _ := kernel.NewProc("GetTickCount").Call()
		if ok != 0 && uint32(now)-info[1] < 60000 {
			return "等待电脑空闲 1 分钟"
		}
	}
	// The regular UI timer already covers foreground checks. Only probe
	// locally before its initial sample or in standalone analysis.
	if s.Fullscreen && !pressureSampling.Load() {
		front, full := foregroundRuleApp()
		if appMatches(meetingApps, front) {
			return "会议应用在前台，已暂停"
		}
		var st uint32
		hr, _, _ := shell.NewProc("SHQueryUserNotificationState").Call(uintptr(unsafe.Pointer(&st)))
		if full || hr == 0 && (st == 3 || st == 4) {
			return "全屏或演示中，已暂停"
		}
	}
	return ""
}
func aiShouldWait() bool { return aiWaitReason(aiStatus()) != "" }
func (a *aiAnalyzer) wait(managed bool, progress func(string)) error {
	for {
		if e := a.ctx.Err(); e != nil {
			return e
		}
		s := aiStatus()
		if managed && s.Background && productMode() == 1 {
			s.IdleOnly = true
		}
		reason := aiWaitReason(s)
		if managed && s.Paused {
			reason = "已暂停"
		}
		if reason == "" {
			a.releaseIdle(time.Now())
			return nil
		}
		a.release()
		progress(reason)
		select {
		case <-a.ctx.Done():
			return a.ctx.Err()
		case <-time.After(time.Second):
		}
	}
}
func aiBegin(scan bool, run func(context.Context, func(string)) (string, error)) error {
	if privateMode() {
		return errors.New("请先退出安全模式。")
	}
	aiService.Lock()
	defer aiService.Unlock()
	if aiService.state.Running || galleryAI.task != nil {
		return errors.New("本地 AI 正在处理其他任务。")
	}
	aiService.state = aiState{Running: true, Indexed: aiService.state.Indexed, Message: "正在准备…"}
	if scan {
		aiService.conf.Resume = true
		aiService.conf.Paused = false
		if err := aiWriteLocked(); err != nil {
			aiService.state.Running = false
			return err
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	aiService.cancel, aiService.done = cancel, done
	go func() {
		defer close(done)
		defer cancel()
		progress := func(msg string) { aiService.Lock(); aiService.state.Message = msg; aiService.Unlock() }
		msg, err := run(ctx, progress)
		aiService.Lock()
		defer aiService.Unlock()
		if err != nil {
			msg = err.Error()
		}
		if ctx.Err() != nil {
			msg = "操作已停止，已完成的结果保留。"
		} else if scan {
			aiService.conf.Resume = false
			aiService.dirty = true
		}
		aiService.state.Running = false
		aiService.state.Background = false
		aiService.state.Message = msg
		aiService.cancel, aiService.done = nil, nil
	}()
	return nil
}
func aiInstall(kind, source string) error {
	if kind != "standard" && kind != "nima" && kind != "chinese" {
		return errors.New("未知模型")
	}
	return aiBegin(false, func(ctx context.Context, progress func(string)) (string, error) {
		e := installAISelection(ctx, kind, source, progress)
		if e == nil {
			aiNewPhotos.Store(true)
		}
		return "模型安装完成。", e
	})
}
func aiDownloadPack(kind string) error {
	permit, e := manualPermit(aiDeskWindow(), networkModel)
	if e != nil {
		return e
	}
	return aiBegin(false, func(ctx context.Context, progress func(string)) (string, error) {
		err := downloadAIKit(permit.bind(ctx), kind, progress)
		if err == nil {
			aiNewPhotos.Store(true)
		}
		return "模型安装完成。", err
	})
}
func aiRemove(kind string) error {
	if aiStatus().Running || galleryAI.task != nil {
		return errors.New("请先停止分析任务。")
	}
	select {
	case aiSlot <- struct{}{}:
		defer func() { <-aiSlot }()
	default:
		return errors.New("模型正在使用中。")
	}
	if kind == "clip" {
		return uninstallClip(clipPath())
	}
	if kind != "nima" && kind != "chinese" {
		return errors.New("未知模型")
	}
	return uninstallAIKit(kind)
}

func aiStart() error {
	aiService.Lock()
	if aiService.state.Running && aiService.state.Background {
		aiService.state.Background = false
		aiService.Unlock()
		aiPause(false)
		return nil
	}
	aiService.Unlock()
	return aiStartWithPolicy(false)
}
func aiStartWithPolicy(background bool) error {
	if catalogLive.Load() == nil {
		return errors.New("请先添加图片文件夹。")
	}
	if !aiModelReady("clip") {
		return errors.New("请先安装 CLIP 视觉模型。")
	}
	screens := make([]renderSize, 0, len(displays.screens))
	for _, m := range displays.screens {
		screens = append(screens, renderDisplay(m))
	}
	return aiBegin(true, func(ctx context.Context, progress func(string)) (string, error) {
		aiService.Lock()
		aiService.state.Background = background
		aiService.Unlock()
		return aiAnalyzeCatalog(ctx, clipPath(), nil, screens, true, progress, clipScanFormat, clipResultFormat)
	})
}
func aiRuntimeTick() {
	aiPrivate.Store(privateMode())
	aiDeskTick()
	now := time.Now()
	if now.Sub(aiLastCheck) < 3*time.Second {
		return
	}
	aiLastCheck = now
	_ = portraitSave()
	aiService.Lock()
	if aiService.dirty {
		if err := aiWriteLocked(); err != nil {
			aiService.state.Message = err.Error()
		}
	}
	enabled := (aiService.conf.Auto || aiService.conf.Resume) && productMode() != 0
	ready := !aiService.state.Running && !aiService.conf.Paused
	aiService.Unlock()
	if !ready || privateMode() || !catalogReady || needsSetup || productBusy() {
		return
	}
	if aiNewPhotos.Load() && galleryAI.task == nil {
		done, total, _ := catalogTaskStatus()
		if total == 0 || done < total {
			return
		}
		aiNewPhotos.Store(false)
		if enabled && aiModelReady("clip") {
			if e := aiStartWithPolicy(true); e != nil {
				aiService.Lock()
				aiService.state.Message = e.Error()
				aiService.Unlock()
			}
		} else {
			c := catalogLive.Load()
			if c != nil {
				n := 0
				c.mu.RLock()
				for _, k := range c.paths {
					if r := c.rows[k]; r != nil && r.AI != nil {
						n++
					}
				}
				c.mu.RUnlock()
				aiService.Lock()
				aiService.state.Indexed = n
				aiService.Unlock()
			}
		}
	}
}

func aiAnalyzeCatalog(ctx context.Context, path string, selection []CatalogItem, screens []renderSize, managed bool, progress func(string), scanFmt, resultFmt string) (string, error) {
	c := catalogLive.Load()
	if c == nil {
		return "", errors.New("图库未就绪。")
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, err := initGraphics()
	if err != nil {
		return "", err
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	a, err := newAIAnalyzer(ctx)
	if err != nil {
		return "", err
	}
	defer a.close()
	a.model = path
	a.people = managed
	wantChinese := visionMode() == 0 && aiModelReady("chinese")
	rebuild := featureRepairQueue(a.db)
	keys := make([]string, 0, len(selection))
	c.mu.RLock()
	if managed {
		keys = prioritizedAnalysis(c.paths, c.rows)
	} else {
		for _, it := range selection {
			keys = append(keys, catKey(it.Path))
		}
	}
	c.mu.RUnlock()
	count, failed, indexed := 0, 0, 0
	var secondary []string
	var offset int
	last := ""
	notify := func(i int) {
		if managed {
			aiService.Lock()
			aiService.state.Done = i + offset
			aiService.state.Total = len(keys) + offset
			aiService.state.Failed = failed
			aiService.state.Indexed = indexed
			aiService.Unlock()
		}
	}
	notify(0)
	for phase := 0; phase < 2; phase++ {
		if phase == 1 {
			if !wantChinese || len(secondary) == 0 {
				break
			}
			// Drop the standard encoder before loading the optional Chinese one.
			a.release()

			offset = len(keys)
			keys = secondary
		}
		for i, key := range keys {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			if i%32 == 0 {
				a.releaseIdle(time.Now())
				if managed && productBusy() {
					if err = a.wait(managed, progress); err != nil {
						return "", err
					}
				}
			}
			c.mu.RLock()
			row := c.rows[key]
			if row == nil || row.Broken || row.Thumb == "" || row.Digest == "" || vaultHidden(row.Path) {
				c.mu.RUnlock()
				notify(i + 1)
				continue
			}
			a.skipContour = row.HealthMark || portraitRisk(row.Path, row.AutoTags) || portraitRisk(row.Path, row.Tags)
			digest, stamp, file, thumb, width, height := row.Digest, row.Stamp, row.Path, row.Thumb, row.Width, row.Height
			prior := row.AI
			stylePending := prior != nil && !prior.Styled && portraitTag(row.AutoTags) && !a.skipContour
			c.mu.RUnlock()
			if !privacyLocalPath(file) {
				notify(i + 1)
				continue
			}
			if phase == 1 {
				if prior == nil || prior.HasChinese {
					notify(i + 1)
					continue
				}
				if err = a.wait(managed, progress); err != nil {
					return "", err
				}
				progress("中文索引 · " + fmt.Sprintf(scanFmt, i+1, len(keys)))
				err = a.chineseOnly(file, digest, stamp)
				if err == nil {
					c.mu.Lock()
					if r := c.rows[key]; r != nil && r.AI != nil && r.Digest == digest && c.db != nil {
						next := *r
						m := *r.AI
						m.HasChinese = true
						next.AI = &m
						if err = c.db.save(&next); err == nil {
							*r = next
						}
					}
					c.mu.Unlock()
				}
				if err != nil {
					failed++
					last = err.Error()
				}
				notify(i + 1)
				continue
			}
			token := ""
			if len(rebuild) > 0 {
				token = a.db.crypt.token("features", aiFeatureKey(digest))
			}
			repair := rebuild[token]
			if wantChinese && (repair || prior == nil || !prior.HasChinese) {
				secondary = append(secondary, key)
			}
			if managed && !repair && !stylePending && prior != nil && (prior.SceneIndexed || aiStatus().Background) && prior.Version == aiVersion && (!a.needNima || prior.HasNima) && (!a.people || prior.People != 0 || aiStatus().Background) && !((prior.People == 2 || prior.People == 0) && !a.skipContour && contourMissing(digest) && !sensitivePending(digest)) {
				indexed++
				notify(i + 1)
				continue
			}
			if err = a.wait(managed, progress); err != nil {
				return "", err
			}
			progress(fmt.Sprintf(scanFmt, i+1, len(keys)))
			err = func() error {
				info, e := os.Stat(file)
				if e != nil {
					return e
				}
				if info.ModTime().UnixNano() != stamp {
					return errors.New("文件已更新，请等待重新索引。")
				}
				if int64(width)*int64(height) > 18_000_000 {
					a.release()
				}
				img, _, _, e := catThumbnail(thumb)
				if errors.Is(e, os.ErrNotExist) && thumb != file {
					img, _, _, e = catThumbnail(file)
				}
				if e != nil {
					return e
				}
				q := qualityAnalyze(img, renderSize{width, height}, screens, qualityDefaults)
				res, e := a.analyze(file, digest, q)
				if e != nil {
					return e
				}
				marks := &aiMarks{Styled: true, People: res.People, Aesthetic: res.Aesthetic, Technical: res.Technical, Fit: res.Fit, Composition: res.Composition, Color: res.Color, Clean: res.Clean, HasNima: res.HasNima, HasChinese: prior != nil && prior.HasChinese, Version: aiVersion}
				if repair && prior != nil && prior.Version == aiVersion {
					*marks = *prior
					marks.HasChinese = false
				}
				tags := aiDesktopLabels(res.Tags, width, height, marks)
				details := visionIndex(file, img, marks)
				tags = styleMerge(tags, details)
				c.mu.Lock()
				defer c.mu.Unlock()
				row = c.rows[key]
				if row == nil || row.Digest != digest || row.Stamp != stamp || c.db == nil {
					return errors.New("图片索引已更改。")
				}
				next := *row
				if row.AI == nil || row.AI.Version != aiVersion {
					next.AutoTags = tags
				} else {
					if !row.AI.SceneIndexed {
						next.AutoTags = styleMerge(slices.Clone(next.AutoTags), details)
					}
					if row.AI.People == 0 && res.People > 1 {
						next.AutoTags = portraitExtend(slices.Clone(next.AutoTags), portraitOnly(res.Tags))
					}
				}
				if stylePending {
					next.AutoTags = styleMerge(next.AutoTags, styleLabels(res.Vector, next.AutoTags, res.People))
				}
				next.AI = marks
				next.Balance = aiBalance(img)
				if e = c.db.save(&next); e != nil {
					return e
				}
				*row = next
				last = fmt.Sprint(tags)
				if count%16 == 0 {
					c.revision.Add(1)
				}
				return nil
			}()
			if err != nil {
				last = err.Error()
				failed++
			} else {
				if repair && a.db.walk("DELETE FROM wf_rebuild WHERE hash=?", nil, token) == nil {
					delete(rebuild, token)
				}
				count++
				indexed++
			}
			notify(i + 1)
		}
	}
	if count > 0 || offset > 0 {
		c.revision.Add(1)
	}
	if !managed {
		aiNewPhotos.Store(true)
	}
	if failed > 0 && count == 0 {
		return "", fmt.Errorf("分析失败 · %s", last)
	}
	return fmt.Sprintf(resultFmt, count, failed, last), nil
}
