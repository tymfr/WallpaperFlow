package desktop

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Keep a single independent, encrypted local backup. It contains user
// decisions only: no biometric vectors, model results or image data.
type peopleMark95 struct {
	Path, Digest, Key, Name string
	Preference              int8
}
type peopleSnapshot95 struct {
	Mode     int
	Created  time.Time
	Settings peopleSettings95
	Marks    []peopleMark95
}

func backupPeople95() (int, error) {
	if !peopleAccess95() || people.settings95.unreadable {
		return 0, errPrivateData
	}
	db, err := peopleDB(people.base)
	if err != nil {
		return 0, err
	}
	defer db.close()
	snap := peopleSnapshot95{Mode: people.mode, Created: time.Now(), Settings: people.settings95}
	var decode error
	err = db.query("SELECT item FROM photos", func(s string) {
		if decode != nil {
			return
		}
		var p struct {
			Path, Digest string
			Manual       map[string]string
			Reference    map[string]int8
		}
		decode = json.Unmarshal([]byte(s), &p)
		if decode != nil || len(p.Manual) == 0 || !personVisible(personMember{Path: p.Path, Digest: p.Digest}) || !privacyLocalPath(p.Path) {
			return
		}
		for key, name := range p.Manual {
			if people.mode == 1 && !strings.HasPrefix(key, "tag/") {
				continue
			}
			snap.Marks = append(snap.Marks, peopleMark95{p.Path, p.Digest, key, name, p.Reference[key]})
		}
	})
	if err != nil {
		return 0, err
	}
	if decode != nil {
		return 0, decode
	}
	return len(snap.Marks), peopleFile95(peopleBackupFile95, snap, true)
}

func readSnapshot95() (peopleSnapshot95, error) {
	var snap peopleSnapshot95
	if err := peopleFile95(peopleBackupFile95, &snap, false); err != nil {
		return snap, err
	}
	if snap.Mode != people.mode || snap.Created.IsZero() || snap.Settings.Tier < 0 || snap.Settings.Tier > 2 {
		return snap, errPrivateData
	}
	return snap, nil
}

func restorePeople95(snap peopleSnapshot95) (int, error) {
	if !peopleAccess95() || snap.Mode != people.mode {
		return 0, errLocalOnly
	}
	db, err := peopleDB(people.base)
	if err != nil {
		return 0, err
	}
	defer db.close()
	if err = db.query("BEGIN IMMEDIATE", nil); err != nil {
		return 0, err
	}
	defer db.query("ROLLBACK", nil)
	n := 0
	for _, m := range snap.Marks {
		if m.Digest == "" || !personVisible(personMember{Path: m.Path, Digest: m.Digest}) || !privacyLocalPath(m.Path) {
			continue
		}
		p, e := peopleRead(db, m.Path)
		if e != nil {
			return 0, e
		}
		if p.Path != m.Path || p.Digest != m.Digest {
			continue
		}
		// Never revive a rejected face or overwrite a newer manual correction.
		if _, ok := p.Manual[m.Key]; ok {
			continue
		}
		found := false
		for _, member := range p.entries(people.mode == 2) {
			if member.Key == m.Key {
				found = true
				break
			}
		}
		if !found {
			continue
		}
		if p.Manual == nil {
			p.Manual = map[string]string{}
		}
		p.Manual[m.Key] = m.Name
		if m.Preference != 0 {
			if p.Reference == nil {
				p.Reference = map[string]int8{}
			}
			p.Reference[m.Key] = m.Preference
		}
		if e = peopleWrite(db, p); e != nil {
			return 0, e
		}
		n++
	}
	old := people.settings95
	next := snap.Settings.copy()
	// Preserve cards and new rules created since the snapshot.
	for name, card := range old.Cards {
		next.Cards[name] = card
	}
	for token, name := range old.Rules {
		next.Rules[token] = name
	}
	if err = savePeopleSettings95(next); err != nil {
		return 0, err
	}
	if err = db.query("COMMIT", nil); err != nil {
		_ = savePeopleSettings95(old)
		return 0, err
	}
	pEpoch20.Add(1)
	return n, nil
}

func (u *peopleUI) backupAction95(restore bool) error {
	prompt := iqText("创建或覆盖这台电脑上的加密备份？包含人工标记、参考偏好和人物设置，不含原图或人脸特征。清除人物数据时一起删除。", "Replace the local encrypted backup of manual marks and People settings? It excludes photos and face vectors and is erased with People data.")
	var snap peopleSnapshot95
	if restore {
		var err error
		snap, err = readSnapshot95()
		if err != nil {
			u.notice = iqText("请先在当前授权模式下备份，或检查备份文件。", "No readable backup for this consent mode.")
			return nil
		}
		prompt = fmt.Sprintf(iqText("合并 %s 的本机备份（%d 条标记）并恢复候选策略？仅补回缺少的标记和设置，跳过内容变化、隐藏照片及已有拒绝和纠正。将清空撤销记录。", "Merge backup from %s (%d marks) and restore candidate policy? Changed or hidden files and existing decisions are skipped. Clears undo history."), snap.Created.Format("2006-01-02 15:04"), len(snap.Marks))
	}
	rev := u.revision
	if !albumConfirm(u.h, prompt) || rev != u.revision || peopleView != u || !peopleAccess95() {
		return nil
	}
	if restore {
		resume := people.follow || people.result != nil && people.refresh
		peopleCancel()
		n, err := restorePeople95(snap)
		if err == nil {
			u.undo, u.history95, u.redo95 = nil, nil, nil
			publishPeople95(nil)
			u.notice = fmt.Sprintf(iqText("已恢复 %d 条标记 · 保留已有纠正", "Restored %d marks · Existing corrections kept"), n)
		}
		people.follow = resume
		peopleRun(false, false)
		return err
	}
	n, err := backupPeople95()
	if err == nil {
		u.notice = fmt.Sprintf(iqText("已加密备份 %d 条标记", "Encrypted backup · %d marks"), n)
	}
	return err
}
