package desktop

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const offlineHeader = "WF-BACKUP-1\n"

var errOfflineBackup = errors.New("密码错误或备份损坏，未更改本机数据。")

func offlineCipher(password, salt []byte) (cipher.AEAD, error) {
	key, e := vaultDerive(password, salt)
	if e != nil {
		return nil, e
	}
	defer clear(key)
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	return cipher.NewGCM(block)
}
func exportOffline(path string, password []byte, a archiveEnvelope) error {
	if !privacyLocalPath(path) || !strings.EqualFold(filepath.Ext(path), ".wfbak") {
		return errLocalOnly
	}
	if !vaultPasswordValid(password, true) {
		return errors.New("备份密码至少需要 8 个字符。")
	}
	raw, e := json.Marshal(a)
	if e != nil || len(raw) > archiveMax {
		return errOfflineBackup
	}
	defer clear(raw)
	salt := make([]byte, 16)
	if _, e = rand.Read(salt); e != nil {
		return e
	}
	block, e := offlineCipher(password, salt)
	if e != nil {
		return e
	}
	payload, e := sealBytes(block, raw, offlineHeader)
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".backup-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(append(append([]byte(offlineHeader), salt...), payload...)); e == nil {
		e = f.Sync()
	}
	if ce := f.Close(); e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}

func importOffline(path string, password []byte) (archiveEnvelope, error) {
	var zero archiveEnvelope
	if !privacyLocalPath(path) || !strings.EqualFold(filepath.Ext(path), ".wfbak") {
		return zero, errLocalOnly
	}
	st, e := os.Lstat(path)
	if e != nil {
		return zero, e
	}
	if !st.Mode().IsRegular() || st.Size() > archiveMax+128 {
		return zero, errOfflineBackup
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return zero, e
	}
	const start = len(offlineHeader) + 16
	if len(b) < start || !bytes.HasPrefix(b, []byte(offlineHeader)) {
		return zero, errOfflineBackup
	}
	block, e := offlineCipher(password, b[len(offlineHeader):start])
	if e != nil {
		return zero, e
	}
	raw, e := openBytes(block, b[start:], offlineHeader)
	if e != nil {
		return zero, errOfflineBackup
	}
	defer clear(raw)
	return archiveDecode(raw)
}

func (u *privacyUI) offline(restore bool) error {
	only := ticked(u.controls[pvOnlyTaste])
	pass := vaultEntry(u.controls[pvPassword])
	defer clear(pass)
	repeat := vaultEntry(u.controls[pvRepeat])
	defer clear(repeat)
	if !vaultPasswordValid(pass, true) {
		return errors.New("备份密码至少需要 8 个字符。")
	}
	kind := "backup"
	if restore {
		kind = "restore"
	} else if !hmac.Equal(pass, repeat) {
		return errors.New("两次密码不一致，请重新输入。")
	}
	path, e := chooseLocalFile(u.h, kind, "")
	if e != nil || path == "" || privacyView != u || privateMode() || vaultLocked() {
		return e
	}
	if product.saving != nil {
		return errors.New("请等待当前备份完成。")
	}
	if restore {
		a, e := importOffline(path, pass)
		if e != nil {
			return e
		}
		if a.Payload.Version == portable110 {
			return errors.New("请从设置中的「随身摄影档案」选择合并策略并导入。")
		}
		if only && a.Payload.Version != portableTaste {
			return errors.New(tr("所选文件是完整备份，请取消仅迁移审美后再恢复。"))
		}
		return stageRestore(appBase, a, catalogLive.Load(), product.conf.Keep, func(favs, notes int) bool {
			prompt := fmt.Sprintf(tr("备份含 %d 项收藏和 %d 条图片记录。将先备份当前配置，再于下次启动恢复设置及匹配的图片记录。继续吗？"), favs, notes)
			if a.Payload.Version == portableTaste {
				prompt = tr("仅替换所有审美档案、评分和偏好？恢复前会备份，重启后生效。")
			}
			if !albumConfirm(u.h, prompt) || privacyView != u || privateMode() || vaultLocked() || product.saving != nil {
				return false
			}
			u.status = tr("已安排下次启动恢复。")
			return true
		})
	}
	var a archiveEnvelope
	if only {
		a, e = collectTaste()
	} else {
		a, e = archiveCollect(appBase, catalogLive.Load())
	}
	if e != nil {
		return e
	}
	if e = exportOffline(path, pass, a); e != nil {
		return e
	}
	u.status = tr("密码备份已保存，请妥善保管文件与密码。")
	return nil
}
