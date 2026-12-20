package release

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Only a signed build gets a publisher pin from release.ps1. A changed
// signing key requires an explicitly approved manual upgrade.
var signerSHA256 string

func Pinned() bool {
	b, e := hex.DecodeString(signerSHA256)
	return e == nil && len(b) == sha256.Size
}
func VerifyPublisher(path string) error {
	invalid := errors.New("无法验证发行者，请手动确认更新。")
	if !Pinned() {
		return invalid
	}
	p, e := windows.UTF16PtrFromString(path)
	if e != nil {
		return e
	}
	var cert *windows.CertContext
	get := windows.NewLazySystemDLL("msi.dll").NewProc("MsiGetFileSignatureInformationW")
	if e = get.Find(); e != nil {
		return e
	}
	r, _, _ := get.Call(uintptr(unsafe.Pointer(p)), 1, uintptr(unsafe.Pointer(&cert)), 0, 0)
	if cert != nil {
		defer windows.CertFreeCertificateContext(cert)
	}
	if r != 0 || cert == nil || cert.EncodedCert == nil || cert.Length == 0 || cert.Length > 1<<20 {
		return invalid
	}
	hash := sha256.Sum256(unsafe.Slice(cert.EncodedCert, cert.Length))
	if !strings.EqualFold(hex.EncodeToString(hash[:]), signerSHA256) {
		return invalid
	}
	return verifyTrust(path, windows.WTD_CACHE_ONLY_URL_RETRIEVAL)
}
