package release

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Use the Windows TLS and proxy stack. No redirects, user credentials or
// cookies are needed by a static, same-origin release feed.
func fetch(u *url.URL, dst io.Writer, limit int64) error {
	if u.Scheme != "https" || u.User != nil || u.Hostname() == "" || u.Port() != "" && u.Port() != "443" {
		return errors.New("只允许 HTTPS 发布源")
	}
	dll := windows.NewLazySystemDLL("winhttp.dll")
	closeHandle := dll.NewProc("WinHttpCloseHandle")
	session, _, err := dll.NewProc("WinHttpOpen").Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("WallpaperFlow"))), 4, 0, 0, 0)
	if session == 0 {
		return err
	}
	defer closeHandle.Call(session)
	if ok, _, e := dll.NewProc("WinHttpSetTimeouts").Call(session, 5000, 8000, 8000, 15000); ok == 0 {
		return e
	}
	conn, _, err := dll.NewProc("WinHttpConnect").Call(session, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(u.Hostname()))), 443, 0)
	if conn == 0 {
		return err
	}
	defer closeHandle.Call(conn)
	req, _, err := dll.NewProc("WinHttpOpenRequest").Call(conn, 0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(u.RequestURI()))), 0, 0, 0, 0x00800000)
	if req == 0 {
		return err
	}
	defer closeHandle.Call(req)
	disabled := uint32(1 | 2 | 4)
	if ok, _, e := dll.NewProc("WinHttpSetOption").Call(req, 63, uintptr(unsafe.Pointer(&disabled)), 4); ok == 0 {
		return e
	}
	if ok, _, e := dll.NewProc("WinHttpSendRequest").Call(req, 0, 0, 0, 0, 0, 0); ok == 0 {
		return e
	}
	if ok, _, e := dll.NewProc("WinHttpReceiveResponse").Call(req, 0); ok == 0 {
		return e
	}
	var status uint32
	size := uint32(4)
	if ok, _, e := dll.NewProc("WinHttpQueryHeaders").Call(req, 19|0x20000000, 0, uintptr(unsafe.Pointer(&status)), uintptr(unsafe.Pointer(&size)), 0); ok == 0 {
		return e
	}
	if status != 200 {
		return fmt.Errorf("HTTP %d", status)
	}
	buf := make([]byte, 65536)
	read := dll.NewProc("WinHttpReadData")
	for {
		var n uint32
		if ok, _, e := read.Call(req, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n))); ok == 0 {
			return e
		}
		if n == 0 {
			return nil
		}
		limit -= int64(n)
		if limit < 0 {
			return errors.New("更新文件过大")
		}
		if _, err = dst.Write(buf[:n]); err != nil {
			return err
		}
	}
}

func signedFile(path string) error { return verifyTrust(path, 0) }
func verifyTrust(path string, flags uint32) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	file := windows.WinTrustFileInfo{Size: uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})), FilePath: p}
	data := windows.WinTrustData{
		ProvFlags: flags,
		Size:      uint32(unsafe.Sizeof(windows.WinTrustData{})), UIChoice: windows.WTD_UI_NONE,
		RevocationChecks: windows.WTD_REVOKE_WHOLECHAIN, UnionChoice: windows.WTD_CHOICE_FILE,
		StateAction: windows.WTD_STATEACTION_VERIFY, FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&file),
	}
	err = windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &data)
	data.StateAction = windows.WTD_STATEACTION_CLOSE
	windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &data)
	if err != nil {
		return fmt.Errorf("数字签名验证失败：%w", err)
	}
	return nil
}

func checkRemote(feed, base, current string) (Result, error) {
	u, err := url.Parse(feed)
	if err != nil {
		return Result{}, err
	}
	var buf bytes.Buffer
	if err = fetch(u, &buf, 65536); err != nil {
		return Result{}, err
	}
	r, err := ReadManifest(&buf, current)
	if err != nil || !r.Newer {
		return r, err
	}
	if !filepath.IsAbs(base) {
		return Result{}, errors.New("更新目录不可用")
	}
	if err = os.MkdirAll(base, 0700); err != nil {
		return Result{}, err
	}
	f, err := os.CreateTemp(base, "download-*.msi")
	if err != nil {
		return Result{}, err
	}
	defer os.Remove(f.Name())
	err = fetch(u.ResolveReference(&url.URL{Path: r.File}), f, 128<<20)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return Result{}, errors.Join(err, closeErr)
	}
	if err = VerifyFile(f.Name(), r.SHA256); err != nil {
		return Result{}, err
	}
	if err = signedFile(f.Name()); err != nil {
		return Result{}, err
	}
	r.Path = filepath.Join(base, r.File)
	return r, os.Rename(f.Name(), r.Path)
}
