package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Owned by the UI thread. The worker receives only an immutable policy
// snapshot and one catalog generation. Feature data never enters backups.
type peopleService struct {
	settings95              peopleSettings95
	mode                    int
	base                    string
	cancel                  context.CancelFunc
	result                  chan personResult
	progress                *peopleProgress
	last                    string
	next                    time.Time
	catalog                 *localCatalog
	revision                uint64
	refresh, paused, follow bool
}

var people peopleService

func peopleStart(base string) {
	peopleStop()
	people.base = base
	var mode int
	if !localProtection.Load() || !privacyLocalPath(base) {
		return
	}
	file := filepath.Join(base, peoplePolicy)
	if !privacyLocalPath(file) {
		return
	}
	st, err := os.Lstat(file)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 4096 {
		return
	}
	cipher, err := os.ReadFile(file)
	if err != nil || !bytes.HasPrefix(cipher, []byte(privateHeader)) {
		return
	}
	raw, e := unprotectLocal(cipher[len(privateHeader):])
	if e == nil && json.Unmarshal(raw, &mode) == nil && (mode == 1 || mode == 2) {
		people.mode = mode
		loadPeopleSettings95()
	}
	people.next = time.Now().Add(20 * time.Second)
}
func peopleCancel() {
	if people.cancel != nil {
		people.cancel()
		<-people.result
		people.cancel = nil
		people.result = nil
	}
}
func peoplePrivate() {
	publishPeople95(nil)
	people.settings95 = peopleSettings95{}
	closePeople()
	peopleCancel()
	people.follow = false
	people.catalog = nil
	people.next = time.Time{}
	people.last = ""
}
func peopleStop() { peoplePrivate(); people = peopleService{} }
func peopleConsent(mode int, erase bool) error {
	if !localProtection.Load() || privateMode() || vaultLocked() || mode < 0 || mode > 2 || people.base == "" || erase && mode != 0 {
		return errLocalOnly
	}
	peopleCancel()
	file := filepath.Join(people.base, peoplePolicy)
	if mode == 0 {
		if e := removePrivateFile(file); e != nil {
			return e
		}
	} else if e := writePrivateBytes(file, []byte(fmt.Sprint(mode)), false); e != nil {
		return e
	}
	people.mode = mode
	pEpoch20.Add(1)
	pCache20 = nil
	pInvalidate20()
	if mode == 0 {
		personalClose20()
		if e := pDiscard20(people.base, 1<<pPeople20); e != nil {
			return e
		}
	}
	publishPeople95(nil)
	people.settings95 = peopleSettings95{}
	if mode != 0 {
		loadPeopleSettings95()
	}
	people.follow = false
	people.paused = false
	people.catalog = nil
	people.last = ""
	if peopleView != nil {
		peopleView.reset()
	}
	if erase {
		if e := peopleClear(people.base); e != nil {
			return e
		}
		people.last = "人物数据已清除"
	}
	if mode != 0 {
		peopleRun(true, true)
	}
	return nil
}
func peopleRun(refresh, first bool) {
	if people.result != nil || people.mode == 0 || vaultLocked() || privateMode() {
		return
	}
	c := catalogLive.Load()
	if c == nil {
		people.last = "等待图库就绪"
		return
	}
	mode, base := people.mode, people.base
	if refresh && first && mode == 2 {
		refresh = false
		people.follow = true
	}
	if refresh {
		people.revision = c.revision.Load()
		people.catalog = c
	}
	progress := &peopleProgress{first: make(chan []personMember, 1)}
	loadPeopleSettings95()
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), peopleTierKey{}, people.settings95.Tier))
	out := make(chan personResult, 1)
	people.result, people.cancel, people.progress, people.refresh = out, cancel, progress, refresh
	people.last = ""
	go func() { defer cancel(); out <- peopleScan(ctx, base, c, mode, refresh, progress) }()
}
func peopleTick(now time.Time) {
	if people.mode == 0 || vaultLocked() || privateMode() || needsSetup {
		return
	}
	if people.result != nil {
		select {
		case partial := <-people.progress.first:
			if peopleView != nil && len(peopleView.entries) == 0 {
				peopleView.show(partial)
			}
		case res := <-people.result:
			people.result, people.cancel = nil, nil
			people.next = now.Add(5 * time.Minute)
			if res.err != nil {
				publishPeople95(nil)
				people.last = "人物索引不可用，请检查本机存储"
				people.follow = false
			} else {
				publishPeople95(res.members)
				people.last = fmt.Sprintf("本轮识别 %d 项 · 跳过 %d 张", len(res.members), res.skipped)
				if people.paused {
					people.last = "已暂停 · 已保存进度"
				}
				if peopleView != nil {
					peopleView.show(res.members)
				}
				if people.follow && !people.paused {
					people.follow = false
					peopleRun(true, false)
				}
			}
		default:
		}
	} else if !people.paused && now.After(people.next) && !productBusy() && (productMode() != 0 || confirmed95 == nil) {
		if c := catalogLive.Load(); c != nil {
			if done, total, paused := catalogTaskStatus(); !paused && done >= total && total > 0 {
				if productMode() == 0 {
					// In power saver only restore cached, explicitly authorized decisions.
					// Never start a model or scan image metadata.
					loadPeopleSettings95()
					if len(people.settings95.Rules) > 0 {
						peopleRun(false, false)
					}
				} else if c != people.catalog || c.revision.Load() != people.revision || peopleView != nil {
					peopleRun(true, true)
				}
				people.next = now.Add(5 * time.Minute)
			}
		}
	}
}
func peopleState() string {
	if people.result == nil {
		return people.last
	}
	note := "正在读取"
	if !people.refresh {
		note = "正在加载"
	} else if people.mode == 2 && !people.follow {
		note = "本机人脸分析"
	}
	if aiStatus().Paused && people.refresh && people.mode == 2 {
		note = "AI 分析已暂停"
	} else if productBusy() {
		note = "等待电脑空闲"
	}
	return fmt.Sprintf("%s   %d / %d", note, people.progress.done.Load(), people.progress.total.Load())
}
