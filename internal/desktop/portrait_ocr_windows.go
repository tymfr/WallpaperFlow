package desktop

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// One optional, hidden Windows PowerShell helper per scan. The command is a
// constant. Image paths go through a private stdin pipe and are never evaluated.
// WinRT OCR uses only OCR packs already installed on this computer.
const riskScript = `
$ErrorActionPreference='Stop'
Add-Type -AssemblyName System.Runtime.WindowsRuntime
$null=[Windows.Storage.StorageFile,Windows.Storage,ContentType=WindowsRuntime]
$null=[Windows.Storage.Streams.IRandomAccessStream,Windows.Storage.Streams,ContentType=WindowsRuntime]
$null=[Windows.Graphics.Imaging.BitmapDecoder,Windows.Graphics.Imaging,ContentType=WindowsRuntime]
$null=[Windows.Graphics.Imaging.SoftwareBitmap,Windows.Graphics.Imaging,ContentType=WindowsRuntime]
$null=[Windows.Media.Ocr.OcrEngine,Windows.Foundation,ContentType=WindowsRuntime]
$null=[Windows.Media.Ocr.OcrResult,Windows.Foundation,ContentType=WindowsRuntime]
$engine=[Windows.Media.Ocr.OcrEngine]::TryCreateFromUserProfileLanguages()
if(!$engine){exit 3}
$method=([System.WindowsRuntimeSystemExtensions].GetMethods()|Where-Object {$_.Name -eq 'AsTask' -and $_.IsGenericMethod -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name.StartsWith('IAsyncOperation')})[0]
function Wait-RiskOperation($operation,$type){
 $task=$method.MakeGenericMethod($type).Invoke($null,@($operation))
 $task.GetAwaiter().GetResult()
}
[Console]::WriteLine('READY')
while($line=[Console]::ReadLine()){
 $stream=$bitmap=$null
 try {
  $path=[Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($line))
  $file=Wait-RiskOperation ([Windows.Storage.StorageFile]::GetFileFromPathAsync($path)) ([Windows.Storage.StorageFile])
  $stream=Wait-RiskOperation ($file.OpenAsync([Windows.Storage.FileAccessMode]::Read)) ([Windows.Storage.Streams.IRandomAccessStream])
  $decoder=Wait-RiskOperation ([Windows.Graphics.Imaging.BitmapDecoder]::CreateAsync($stream)) ([Windows.Graphics.Imaging.BitmapDecoder])
  if(([int64]$decoder.PixelWidth*$decoder.PixelHeight) -gt 18000000){throw 'bounds'}
  $bitmap=Wait-RiskOperation ($decoder.GetSoftwareBitmapAsync()) ([Windows.Graphics.Imaging.SoftwareBitmap])
  $result=Wait-RiskOperation ($engine.RecognizeAsync($bitmap)) ([Windows.Media.Ocr.OcrResult])
  [Console]::WriteLine('OK'+[Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($result.Text)))
 }catch{[Console]::WriteLine('ERR')}
 finally{
  if($bitmap){$bitmap.Dispose()}
  if($stream){$stream.Dispose()}
 }
}
`

type riskOCR struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader
}

func riskOCRStart(ctx context.Context) (*riskOCR, error) {
	system, e := windows.GetSystemDirectory()
	if e != nil {
		return nil, e
	}
	cmd := exec.CommandContext(ctx, filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NoLogo", "-NonInteractive", "-Command", riskScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	in, e := cmd.StdinPipe()
	if e != nil {
		return nil, e
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		return nil, e
	}
	if e = cmd.Start(); e != nil {
		return nil, e
	}
	worker := &riskOCR{cmd, in, bufio.NewReader(out)}
	if worker.line() != "READY" {
		worker.close()
		return nil, errors.New("本机 OCR 不可用")
	}
	return worker, nil
}
func (w *riskOCR) line() string {
	t := time.AfterFunc(15*time.Second, func() { _ = w.cmd.Process.Kill() })
	defer t.Stop()
	s, _ := w.out.ReadString('\n')
	return strings.TrimSpace(s)
}
func (w *riskOCR) inspect(path string) (int, bool) {
	if !privacyLocalPath(path) || vaultHidden(path) {
		return 0, false
	}
	if _, e := fmt.Fprintln(w.in, base64.StdEncoding.EncodeToString([]byte(path))); e != nil {
		return 0, false
	}
	s, ok := strings.CutPrefix(w.line(), "OK")
	if !ok {
		return 0, false
	}
	b, e := base64.StdEncoding.DecodeString(s)
	if e != nil {
		return 0, false
	}
	return sensitiveText(string(b)), true
}
func (w *riskOCR) close() {
	if w != nil {
		_ = w.in.Close()
		_ = w.cmd.Wait()
	}
}
