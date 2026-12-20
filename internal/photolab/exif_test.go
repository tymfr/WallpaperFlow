package photolab

import (
	"bytes"
	"encoding/binary"
	"math"
	"strings"
	"testing"
)

func testCameraPacket(o binary.ByteOrder) []byte {
	var b bytes.Buffer
	put := func(v any) {
		if err := binary.Write(&b, o, v); err != nil {
			panic(err)
		}
	}
	if o == binary.LittleEndian {
		b.WriteString("II")
	} else {
		b.WriteString("MM")
	}
	put(uint16(42))
	put(uint32(8))
	field := func(id, typ uint16, count uint32, at uint32) { put(id); put(typ); put(count); put(at) }
	short := func(id, q uint16) { put(id); put(uint16(3)); put(uint32(1)); put(q); put(uint16(0)) }
	put(uint16(2))
	field(0x110, 2, 7, 38)
	field(0x8769, 4, 1, 46)
	put(uint32(0))
	b.WriteString("Camera\x00\x00")
	const n = 17
	const offset = 46 + 6 + n*12
	put(uint16(n))
	field(0x920a, 5, 1, offset)
	field(0x829d, 5, 1, offset+8)
	field(0x829a, 5, 1, offset+16)
	field(0x9204, 10, 1, offset+24)
	field(0x9206, 5, 1, offset+32)
	short(0x8827, 400)
	short(0xa405, 127)
	short(0xa402, 1)
	short(0xa403, 0)
	short(0x9207, 5)
	short(0x9209, 1)
	short(0xa40c, 2)
	field(0xa434, 2, 11, offset+40)
	field(0x9003, 2, 20, offset+51)
	field(0x131, 2, 6, offset+71)
	field(0x8769, 4, 1, 8) // circular link must not re-enter the parent
	field(0x10f, 2, 513, offset+40)
	put(uint32(0))
	for _, i := range []int32{85, 1, 14, 10, 1, 2000, -2, 3, 375, 100} {
		put(i)
	}
	b.WriteString("85mm F1.2L\x002026:12:01 12:01:01\x00Tools\x00")
	return b.Bytes()
}
func TestPhotoEXIFPackets(t *testing.T) {
	for _, o := range []binary.ByteOrder{binary.BigEndian, binary.LittleEndian} {
		tiff := testCameraPacket(o)
		n := len(tiff)
		jpg := append([]byte{255, 216, 255, 225, 0, 6, 'x', 'm', 'p', 0, 255, 225, byte((n + 8) >> 8), byte(n + 8)}, []byte("Exif\x00\x00")...)
		png := append([]byte("\x89PNG\r\n\x1a\n"), 0, 0, byte(n>>8), byte(n), 'e', 'X', 'I', 'f')
		webp := append([]byte("RIFF____WEBPEXIF"), byte(n), byte(n>>8), 0, 0)
		for _, p := range [][]byte{nil, jpg, png, webp} {
			src := append(p, tiff...)
			e, err := ReadEXIF(bytes.NewReader(src))
			if err != nil || e.Camera != "Camera" || e.Make != "" || e.Lens != "85mm F1.2L" || e.Captured != "2026:12:01 12:01:01" || e.Software != "Tools" || e.Focal != 85 || e.Equivalent != 127 || e.Aperture != 1.4 || e.Shutter != .0005 || e.ISO != 400 || !e.HasBias || math.Abs(e.Bias+2.0/3) > 1e-6 || e.Distance != 3.75 || e.Focus != "近距离" || e.Metering != "评价测光" || e.ExposureMode != "手动曝光" || e.WhiteBalance != "自动" || e.Flash != "已触发" {
				t.Fatalf("%s %+v %v", o, e, err)
			}
			if e.ShutterText() != "1/2000 s" || !strings.Contains(e.Summary(), "F1.4") {
				t.Fatal(e.Summary())
			}
			for i := 0; i < len(src); i++ {
				ReadEXIF(bytes.NewReader(src[:i]))
			}
		}
	}
}
func TestPhotoEXIFMalformed(t *testing.T) {
	o := binary.LittleEndian
	b := testCameraPacket(o)
	o.PutUint32(b[48+8:], math.MaxUint32)
	o.PutUint32(b[46+6+17*12+12:], 0)
	o.PutUint32(b[46+6+17*12+24:], 0)
	e, err := ReadEXIF(bytes.NewReader(b))
	if err != nil || e.Focal != 0 || e.Aperture != 0 || !e.HasBias || e.Bias != 0 || e.ISO != 400 {
		t.Fatal(e, err)
	}
	for _, data := range [][]byte{[]byte("II*\x00\xff\xff\xff\xff"), []byte("RIFF____WEBPEXIF\xff\xff\xff\xff"), []byte("\xff\xd8\xff\xe1\x00\x01xx")} {
		if _, err = ReadEXIF(bytes.NewReader(data)); err == nil {
			t.Fatal("accepted malformed block")
		}
	}
	if z, err := ReadEXIF(strings.NewReader("\xff\xd8\xff\xda____")); err != nil || z != (EXIF{}) || z.Summary() != "" {
		t.Fatal(z, err)
	}
}
func FuzzPhotoEXIF(f *testing.F) {
	f.Add(testCameraPacket(binary.LittleEndian))
	f.Add(testCameraPacket(binary.BigEndian))
	f.Add([]byte("RIFF____WEBP"))
	f.Fuzz(func(t *testing.T, b []byte) { _, _ = ReadEXIF(bytes.NewReader(b)) })
}
