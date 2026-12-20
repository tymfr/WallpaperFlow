package desktop

import (
	"os"
	"runtime"
	"testing"
	"unsafe"
)

func TestPeopleGraph(t *testing.T) {
	if !peopleGraphsOK() {
		t.Fatal("unexpected embedded face models")
	}
	if _, err := clipAPI(); err != nil && os.Getenv("WF_CROP_FIXTURE") == "" {
		t.Skip("optional system ONNX Runtime unavailable")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var g peopleGraphs
	if e := g.open(); e != nil {
		t.Fatal(e)
	}
	defer g.close()
	v := make([]float32, 128)
	input := make([]float32, 3*112*112)
	if e := g.match.runInto(v, "fc1", clipInput{"data", unsafe.Pointer(&input[0]), uintptr(4 * len(input)), 1, []int64{1, 3, 112, 112}}); e != nil {
		t.Fatal(e)
	}
	if os.Getenv("WF_CROP_FIXTURE") == "" {
		return
	}
	token, e := initGraphics()
	if e != nil {
		t.Fatal(e)
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	img, e := renderOpen(os.Getenv("WF_CROP_FIXTURE"), true)
	if e != nil {
		t.Fatal(e)
	}
	defer img.close()
	faces, e := detectSubjectPoints(img, g.detect, true)
	if e != nil || len(faces) == 0 {
		t.Fatal("detect", e)
	}
	a, e := g.vector(img, faces[0])
	if e != nil || len(a) != 128 {
		t.Fatal("vector", e)
	}
	f := faces[0]
	for i := range f.points {
		f.points[i][0]++
	}
	b, e := g.vector(img, f)
	if e != nil || personCosine(a, b) < .65 {
		t.Fatal("pose jitter", e, personCosine(a, b))
	}
	t.Log("matched shifted public fixture", personCosine(a, b))
}
