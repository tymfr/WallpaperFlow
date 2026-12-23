package desktop

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const syncFile110 = "journey-local.json"

// Machine-only configuration. Neither the directory nor the wrapped secret
// belongs to archiveFiles. Periodic work writes one device-specific file.
type sync110 struct {
	Path   string
	Scope  uint
	Secret []byte
}

var travelSync110 sync110
var syncNext110 time.Time
var syncHash110, syncNotice110 string

func loadSync110() {
	travelSync110 = sync110{}
	syncHash110 = ""
	syncNotice110 = ""
	var s sync110
	if localProtection.Load() && readJSON(syncFile110, &s) == nil && s.Path != "" {
		if validSync110(s) {
			travelSync110 = s
		} else {
			syncNotice110 = "定期导出未启动，请检查目录和权限。"
		}
	}
	syncNext110 = time.Now().Add(3 * time.Minute)
}
func validSync110(s sync110) bool {
	if len(s.Secret) == 0 || s.Scope == 0 || s.Scope&^shareAll110 != 0 || !privacyLocalPath(s.Path) || filepath.Clean(s.Path) != s.Path || vaultHidden(s.Path) || safeFolder(filepath.Dir(s.Path)) != nil {
		return false
	}
	id := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(s.Path), "WF-"), ".wfbak")
	_, e := hex.DecodeString(id)
	return e == nil && len(id) == 24 && filepath.Base(s.Path) == "WF-"+id+".wfbak"
}
func stopSync110() error {
	if e := os.Remove(dataPath(syncFile110)); e != nil && !os.IsNotExist(e) {
		return e
	}
	clear(travelSync110.Secret)
	travelSync110 = sync110{}
	syncHash110 = ""
	syncNotice110 = "已停止定期导出。"
	return nil
}

func (u *journeyUI110) beginSync(scope uint, pass []byte) error {
	folder, e := chooseFolder(u.h, "指定定期导出文件夹（普通本机目录）")
	if e != nil || folder == "" || !u.active() {
		return e
	}

	// Generate a per-device, random filename without using a hostname or account.
	var id [12]byte
	if _, e = rand.Read(id[:]); e != nil {
		return e
	}
	path := filepath.Join(folder, "WF-"+hex.EncodeToString(id[:])+".wfbak")
	secret, e := protectLocal(pass)
	if e != nil {
		return e
	}
	s := sync110{path, scope, secret}
	if !validSync110(s) {
		return errLocalOnly
	}
	a, omitted, e := collectJourney110(scope)
	if e != nil {
		return e
	}
	if !albumConfirm(u.h, fmt.Sprintf("启用定期加密导出？\r\n%s\r\n\r\n%s\r\n未索引或受保护的项目跳过 %d 条。每 5 分钟检查变更并更新本机专属文件。密码由当前 Windows 用户保护，在其他电脑上需手动导入并确认。", path, preview110(a.Payload), omitted)) || !u.active() {
		return nil
	}
	if e = exportOffline(path, pass, a); e != nil {
		return e
	}
	if e = writeSync110(s); e != nil {
		return e
	}
	travelSync110 = s
	syncHash110 = a.Digest
	syncNext110 = time.Now().Add(5 * time.Minute)
	syncNotice110 = "已开启定期导出，其他电脑通过「导入与预览」合并。"
	u.refresh()
	return nil
}
func writeSync110(s sync110) error {
	if !localProtection.Load() || !validSync110(s) {
		return errLocalOnly
	}
	return atomicJSON(dataPath(syncFile110), s)
}
func tickSync110(now time.Time) {
	s := travelSync110
	if s.Path == "" || now.Before(syncNext110) || privateMode() || !vaultGalleryAllowed() || !localProtection.Load() || product.saving != nil || photoStudio != nil || needsSetup {
		return
	}
	syncNext110 = now.Add(5 * time.Minute)
	if _, e := os.Stat(dataPath("pending-restore.json")); !os.IsNotExist(e) {
		return
	}
	if done, total, _ := catalogTaskStatus(); done < total {
		return
	}
	if e := writeSnapshot110(s); e != nil {
		syncNotice110 = "定期导出暂停 · " + e.Error()
	} else {
		syncNotice110 = "上次定期检查 " + now.Format("01-02 15:04") + " · 仅在变更时写入"
	}
	if u := journeyView110; u != nil {
		u.refresh()
	}
}
func writeSnapshot110(s sync110) error {
	if !validSync110(s) {
		return errLocalOnly
	}
	a, omitted, e := collectJourney110(s.Scope)
	if e != nil {
		return e
	}
	if omitted > 0 {
		return errors.New("存在未索引或受保护的项目，保留上一份档案。")
	}
	if info, e := os.Lstat(s.Path); e == nil {
		if !info.Mode().IsRegular() {
			return errLocalOnly
		}
		if syncHash110 == a.Digest {
			return nil
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	pass, e := unprotectLocal(s.Secret)
	if e != nil {
		return errPrivateData
	}
	defer clear(pass)
	if e = exportOffline(s.Path, pass, a); e != nil {
		return e
	}
	syncHash110 = a.Digest
	return nil
}
