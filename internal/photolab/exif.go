package photolab

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode"
)

// EXIF contains only shooting metadata. No coordinates, serial numbers,
// thumbnails, captions, author, or proprietary MakerNotes enter the cache.
// A zero quantity is missing, except for an explicit exposure bias of zero.
// Shutter is measured in seconds, focal lengths in mm, Distance in metres.
type EXIF struct {
	Make, Camera, Lens, LensMake, Captured, Software                         string
	WhiteBalance, Metering, Flash, Focus, ExposureMode, Program, LightSource string
	Focal, Equivalent, Aperture, Shutter, Bias, Distance                     float64
	ISO                                                                      int
	HasBias                                                                  bool
}

func (e EXIF) ShutterText() string {
	if e.Shutter <= 0 {
		return ""
	}
	if e.Shutter < 1 && math.Abs(math.Round(1/e.Shutter)*e.Shutter-1) < .001 {
		return fmt.Sprintf("1/%.0f s", 1/e.Shutter)
	}
	return strconv.FormatFloat(e.Shutter, 'g', 5, 64) + " s"
}
func (e EXIF) Summary() string {
	var out []string
	if e.Focal > 0 {
		out = append(out, fmt.Sprintf("%.4g mm", e.Focal))
	}
	if e.Aperture > 0 {
		out = append(out, fmt.Sprintf("F%.3g", e.Aperture))
	}
	if e.Shutter > 0 {
		out = append(out, e.ShutterText())
	}
	if e.ISO > 0 {
		out = append(out, fmt.Sprintf("ISO %d", e.ISO))
	}
	return strings.Join(out, "  ·  ")
}

const maxPacket = 2 << 20

var errEXIF = errors.New("invalid EXIF block")

// ReadEXIF scans JPEG, PNG, WebP or TIFF. Missing metadata is normal and
// returns the zero value. Bound the scan, packet allocation and directory
// count independently so a malformed file cannot exhaust a batch worker.
func ReadEXIF(src io.Reader) (EXIF, error) {
	r := bufio.NewReader(io.LimitReader(src, 16<<20))
	h, err := r.Peek(8)
	if err != nil {
		return EXIF{}, err
	}
	png := string(h) == "\x89PNG\r\n\x1a\n"
	jpeg := h[0] == 255 && h[1] == 216
	switch {
	case jpeg:
		r.Discard(2)
	case png:
		r.Discard(8)
	case string(h[:4]) == "RIFF":
		if _, err = r.Discard(8); err != nil {
			return EXIF{}, err
		}
		b, err := r.Peek(4)
		if err != nil || string(b) != "WEBP" {
			return EXIF{}, err
		}
		r.Discard(4)
	case string(h[:2]) == "II" || string(h[:2]) == "MM":
		b, err := io.ReadAll(io.LimitReader(r, maxPacket))
		if err != nil {
			return EXIF{}, err
		}
		return parseTIFF(b)
	default:
		return EXIF{}, nil
	}
	for range 2048 {
		var n, skip int64
		var candidate bool
		if jpeg {
			mark, err := r.ReadByte()
			if err != nil || mark != 255 {
				return EXIF{}, errEXIF
			}
			for mark == 255 {
				mark, err = r.ReadByte()
				if err != nil {
					return EXIF{}, err
				}
			}
			if mark == 0xda || mark == 0xd9 {
				return EXIF{}, nil
			}
			if mark == 1 || mark >= 0xd0 && mark <= 0xd7 {
				continue
			}
			var size uint16
			if err = binary.Read(r, binary.BigEndian, &size); err != nil || size < 2 {
				return EXIF{}, errEXIF
			}
			n = int64(size) - 2
			candidate = mark == 0xe1
		} else {
			var head [8]byte
			if _, err = io.ReadFull(r, head[:]); err != nil {
				if err == io.EOF {
					return EXIF{}, nil
				}
				return EXIF{}, err
			}
			if png {
				kind := string(head[4:])
				if kind == "IEND" {
					return EXIF{}, nil
				}
				n = int64(binary.BigEndian.Uint32(head[:]))
				skip = 4
				candidate = kind == "eXIf"
			} else {
				n = int64(binary.LittleEndian.Uint32(head[4:]))
				skip = n % 2
				candidate = string(head[:4]) == "EXIF"
			}
		}
		if candidate {
			if n > maxPacket {
				return EXIF{}, errEXIF
			}
			pkt := make([]byte, n)
			if _, err = io.ReadFull(r, pkt); err != nil {
				return EXIF{}, err
			}
			prefix := []byte("Exif\x00\x00")
			if !jpeg || bytes.HasPrefix(pkt, prefix) {
				return parseTIFF(bytes.TrimPrefix(pkt, prefix))
			}
			n = 0
		}
		if _, err = io.CopyN(io.Discard, r, n+skip); err != nil {
			return EXIF{}, err
		}
	}
	return EXIF{}, errEXIF
}

type exifField struct {
	binary.ByteOrder
	kind uint16
	data []byte
}

func (f exifField) label() string {
	if f.kind != 2 {
		return ""
	}
	b, _, _ := bytes.Cut(f.data, []byte{0})
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, string(b))), " ")
}
func (f exifField) value() (float64, bool) {
	b := f.data
	switch f.kind {
	case 3:
		return float64(f.Uint16(b)), true
	case 4:
		return float64(f.Uint32(b)), true
	case 5, 10:
		a, d := f.Uint32(b), f.Uint32(b[4:])
		if d == 0 || f.kind == 5 && a == math.MaxUint32 {
			return 0, false
		}
		if f.kind == 10 {
			return float64(int32(a)) / float64(int32(d)), true
		}
		return float64(a) / float64(d), true
	}
	return 0, false
}

func parseTIFF(b []byte) (EXIF, error) {
	var e EXIF
	if len(b) < 8 {
		return e, errEXIF
	}
	var o binary.ByteOrder
	switch string(b[:2]) {
	case "II":
		o = binary.LittleEndian
	case "MM":
		o = binary.BigEndian
	default:
		return e, errEXIF
	}
	if o.Uint16(b[2:]) != 42 {
		return e, errEXIF
	}
	first := o.Uint32(b[4:])
	off := first
	for pass := 0; pass < 2; pass++ {
		if off < 8 || uint64(off)+2 > uint64(len(b)) {
			return e, errEXIF
		}
		n := int(o.Uint16(b[off:]))
		if n > 2048 || int(off)+2+n*12 > len(b) {
			return e, errEXIF
		}
		dir := b[off+2:]
		off = 0
		for i := range n {
			ent := dir[i*12:][:12]
			tag, kind, count := o.Uint16(ent), o.Uint16(ent[2:]), o.Uint32(ent[4:])
			var size uint32
			switch kind {
			case 2:
				if count == 0 || count > 512 {
					continue
				}
				size = count
			case 3, 4, 5, 10:
				if count != 1 {
					continue
				}
				switch kind {
				case 3:
					size = 2
				case 4:
					size = 4
				default:
					size = 8
				}
			default:
				continue
			}
			data := ent[8:]
			if size > 4 {
				at := o.Uint32(data)
				if at < 8 || uint64(at)+uint64(size) > uint64(len(b)) {
					continue
				}
				data = b[at:]
			}
			if tag == 0x8769 && pass == 0 && kind == 4 {
				off = o.Uint32(data)
				continue
			}
			e.field(tag, exifField{o, kind, data[:size]})
		}
		if off == 0 || off == first {
			break
		}
	}
	return e, nil
}
func (e *EXIF) field(tag uint16, f exifField) {
	switch tag {
	case 0x10f:
		e.Make = f.label()
	case 0x110:
		e.Camera = f.label()
	case 0x131:
		e.Software = f.label()
	case 0x9003:
		e.Captured = f.label()
	case 0xa433:
		e.LensMake = f.label()
	case 0xa434:
		e.Lens = f.label()
	}
	v, ok := f.value()
	if !ok {
		return
	}
	if tag == 0x9204 {
		if math.Abs(v) <= 100 {
			e.Bias, e.HasBias = v, true
		}
		return
	}
	if v < 0 {
		return
	}
	switch tag {
	case 0x829a:
		if v <= 86400 {
			e.Shutter = v
		}
	case 0x829d:
		if v <= 1024 {
			e.Aperture = v
		}
	case 0x920a:
		if v <= 1e6 {
			e.Focal = v
		}
	case 0xa405:
		if v < 65535 {
			e.Equivalent = v
		}
	case 0x9206:
		if v < 1e6 {
			e.Distance = v
		}
	}
	if f.kind != 3 && f.kind != 4 {
		return
	}
	code := int(v)
	switch tag {
	case 0x8827:
		if code < 65535 && (e.ISO == 0 || code > 0) {
			e.ISO = code
		}
	case 0x8833:
		if code > 0 && code < 1e8 {
			e.ISO = code
		}
	case 0xa403:
		e.WhiteBalance = map[int]string{0: "自动", 1: "手动"}[code]
	case 0x9207:
		e.Metering = map[int]string{1: "平均", 2: "中央重点", 3: "点测光", 4: "多点", 5: "评价测光", 6: "局部"}[code]
	case 0x9209:
		if code&1 == 1 {
			e.Flash = "已触发"
		} else if code&32 != 0 {
			e.Flash = "无闪光功能"
		} else {
			e.Flash = "未触发"
		}
	case 0xa402:
		e.ExposureMode = map[int]string{0: "自动曝光", 1: "手动曝光", 2: "自动包围曝光"}[code]
	case 0x8822:
		e.Program = map[int]string{1: "手动", 2: "程序自动", 3: "光圈优先", 4: "快门优先", 5: "创意", 6: "运动", 7: "人像", 8: "风景"}[code]
	// SubjectDistanceRange is not an AF method. Don't infer autofocus mode.
	case 0xa40c:
		e.Focus = map[int]string{1: "微距范围", 2: "近距离", 3: "远距离"}[code]
	case 0x9208:
		e.LightSource = map[int]string{1: "日光", 2: "荧光灯", 3: "钨丝灯", 4: "闪光", 9: "晴天", 10: "多云", 11: "阴影"}[code]
	}
}
