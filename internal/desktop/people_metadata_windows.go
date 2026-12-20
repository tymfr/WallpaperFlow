package desktop

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

const maxPersonPacket = 2 << 20

// Legacy Windows photo editors often write GBK bytes into EXIF "ASCII"
// fields. Use an explicit code page, independent of the machine locale.
var personConvert = kernel.NewProc("MultiByteToWideChar")

func personCodePage(b []byte, code uintptr) string {
	if len(b) == 0 || len(b) > maxPersonPacket {
		return ""
	}
	out := make([]uint16, len(b))
	n, _, _ := personConvert.Call(code, 8, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), uintptr(unsafe.Pointer(&out[0])), uintptr(len(out)))
	if n == 0 {
		return ""
	}
	return string(utf16.Decode(out[:n]))
}
func personText(b []byte) string {
	if len(b) >= 2 && (b[0] == 0xff && b[1] == 0xfe || b[0] == 0xfe && b[1] == 0xff) {
		return personUTF(b, b[0] == 0xff)
	}
	if utf8.Valid(b) {
		return strings.TrimPrefix(string(b), "\ufeff")
	}
	return personCodePage(b, 936)
}

type personTag struct {
	Name   string
	Source string
	Area   [4]float64 // normalized left, top, width, height
}
type photoNames []personTag

func cleanPerson(s string) string {
	s = strings.Join(strings.Fields(strings.Trim(s, "\ufeff\x00 \t\r\n")), " ")
	if s == "" || utf8.RuneCountInString(s) > 64 || !utf8.ValidString(s) || strings.ContainsAny(s, "<>\\/|=\ufffd") || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return ""
	}
	switch strings.ToLower(s) {
	case "unknown", "未命名", "未知", "anonymous", "none", "null", "n/a":
		return ""
	}
	return s
}
func (names *photoNames) put(s, source string, a [4]float64) {
	s = cleanPerson(s)
	if s == "" {
		return
	}
	if !(a[0] >= 0 && a[1] >= 0 && a[2] > 0 && a[3] > 0 && a[0]+a[2] <= 1.01 && a[1]+a[3] <= 1.01) {
		a = [4]float64{}
	}
	for i, old := range *names {
		if strings.EqualFold(old.Name, s) {
			if old.Area == [4]float64{} && a[2] > 0 {
				(*names)[i] = personTag{s, source, a}
			}
			return
		}
	}
	if len(*names) < 64 {
		*names = append(*names, personTag{s, source, a})
	}
}
func (names *photoNames) list(s, source string) {
	for _, name := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(",;；、，|\r\n\x00", r) }) {
		names.put(name, source, [4]float64{})
	}
}

// A caption is only a hint when the writer explicitly labels the subject.
// Artist, creator, copyright, camera model, plain keywords and GPS are ignored.
func personCaptionLabel(text string) bool {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "人物", "人物姓名", "人物名单", "出镜", "模特", "姓名", "person", "people", "personinimage", "person shown", "persons shown", "出镜人", "出镜者", "出镜人物", "人物名称", "人物标签":
		return true
	}
	return false
}

func (names *photoNames) caption(s string) {
	// A second labelled field (e.g. 摄影师) ends the preceding list.
	for _, line := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune("\n\r|\x00", r) }) {
		taking := false
		for _, part := range strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(",;；、，", r) }) {
			if i := strings.IndexAny(part, "：:="); i >= 0 {
				taking = personCaptionLabel(part[:i])
				_, size := utf8.DecodeRuneInString(part[i:])
				part = part[i+size:]
			}
			if taking && !strings.ContainsAny(part, "：:。=") {
				names.put(part, "姓名标注", [4]float64{})
			}
		}
	}
}
func personUTF(b []byte, le bool) string {
	var order binary.ByteOrder = binary.BigEndian
	if le {
		order = binary.LittleEndian
	}
	data := make([]uint16, len(b)/2)
	for i := range data {
		data[i] = order.Uint16(b[i*2:])
	}
	return strings.Trim(string(utf16.Decode(data)), "\ufeff\x00")
}

type metaScope struct {
	tag                      xml.Name
	text                     []byte
	source                   string
	region                   *faceTagArea
	person, details, caption bool
}
type faceTagArea struct {
	kind, name string
	area       [4]float64
	ms         bool
}

func (f *faceTagArea) field(t xml.Name, v string) {
	key := strings.ToLower(t.Local)
	switch key {
	case "persondisplayname":
		f.ms = true
		f.name = v
	case "name":
		if !f.ms && !strings.Contains(strings.ToLower(t.Space), "creator") {
			f.name = v
		}
	case "type":
		f.kind = v
	case "rectangle":
		parts := strings.Split(v, ",")
		if len(parts) == 4 {
			f.ms = true
			for i, s := range parts {
				f.area[i], _ = strconv.ParseFloat(strings.TrimSpace(s), 64)
			}
		}
	case "x", "y", "w", "h":
		i := strings.Index("xywh", key)
		f.area[i], _ = strconv.ParseFloat(v, 64)
	}
}
func (names *photoNames) xmp(b []byte) {
	if len(b) == 0 || len(b) > maxPersonPacket {
		return
	}
	b = []byte(personText(b))
	d := xml.NewDecoder(bytes.NewReader(bytes.Trim(b, " \r\t\n\x00")))
	// Packet bytes are normalized to UTF-8 above. Accept matching legacy
	// declarations without invoking external readers or resolving DTDs.
	d.CharsetReader = func(label string, r io.Reader) (io.Reader, error) {
		switch strings.ToLower(label) {
		case "gb2312", "gbk", "cp936", "windows-936", "utf-16", "utf-16le", "utf-16be":
			return r, nil
		}
		return nil, io.ErrUnexpectedEOF
	}
	var out photoNames
	stack := []metaScope{{}}
	for {
		token, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil || len(stack) > 64 {
			return
		}
		p := &stack[len(stack)-1]
		switch x := token.(type) {
		case xml.StartElement:
			tag := strings.ToLower(x.Name.Local)
			s := metaScope{tag: x.Name, region: p.region, person: p.person, source: p.source, details: p.details, caption: p.caption}
			if tag == "li" || tag == "region" {
				for i := len(stack) - 1; i > 0; i-- {
					k := strings.ToLower(stack[i].tag.Local)
					if k == "regionlist" || k == "regions" {
						s.region = &faceTagArea{}
						break
					}
					if k == "li" {
						break
					}
				}
			}
			switch tag {
			case "personinimage":
				s.person = true
				s.source = "IPTC"
			case "persondisplayname":
				s.person = true
				s.source = "Microsoft"
			case "personinimagewdetails":
				s.details = true
			case "personname":
				s.person = s.details
				s.source = "IPTC"
			case "description", "usercomment", "imagedescription", "subject", "keywords", "headline", "title":
				s.caption = tag != "description" || !strings.Contains(x.Name.Space, "rdf-syntax")
			case "creator", "artist", "copyright", "model", "make", "lensmodel", "author", "credit", "creatorcontactinfo":
				s.caption = false
				s.person = false
				s.region = nil
			}
			for _, a := range x.Attr {
				if a.Name.Space == "xmlns" || a.Name.Local == "xmlns" {
					continue
				}
				if s.region != nil {
					s.region.field(a.Name, a.Value)
				}
				switch strings.ToLower(a.Name.Local) {
				case "personinimage":
					out.list(a.Value, "IPTC")
				case "persondisplayname":
					if s.region == nil {
						out.list(a.Value, "Microsoft")
					}
				case "personname":
					if s.details {
						out.list(a.Value, "IPTC")
					}
				case "description", "usercomment", "imagedescription", "subject", "keywords":
					out.caption(a.Value)
				}
			}
			stack = append(stack, s)
		case xml.CharData:
			if len(p.text)+len(x) <= 8192 {
				p.text = append(p.text, x...)
			}
		case xml.EndElement:
			if len(stack) < 2 {
				return
			}
			v := strings.TrimSpace(string(p.text))
			f := p.region
			if v != "" {
				if f != nil {
					f.field(p.tag, v)
				}
				if p.person && f == nil {
					out.list(v, p.source)
				} else if p.caption {
					out.caption(v)
				}
			}
			stack = stack[:len(stack)-1]
			if f != nil && f != stack[len(stack)-1].region {
				if f.ms {
					out.put(f.name, "Microsoft", f.area)
				} else if strings.EqualFold(f.kind, "Face") {
					f.area[0] -= f.area[2] / 2
					f.area[1] -= f.area[3] / 2
					out.put(f.name, "MWG", f.area)
				}
			}
		}
	}
	for _, n := range out {
		names.put(n.Name, n.Source, n.Area)
	}
}

func (names *photoNames) exif(b []byte) {
	if len(b) < 8 {
		return
	}
	var order binary.ByteOrder
	switch string(b[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return
	}
	if order.Uint16(b[2:]) != 42 {
		return
	}
	todo := []int{int(order.Uint32(b[4:]))}
	for len(todo) > 0 && len(todo) <= 2 {
		off := todo[0]
		todo = todo[1:]
		if off < 8 || off+2 > len(b) {
			return
		}
		n := int(order.Uint16(b[off:]))
		if n > 1024 || off+2+n*12 > len(b) {
			return
		}
		for i := range n {
			ent := b[off+2+i*12:]
			id := order.Uint16(ent)
			if id == 0x8769 && off == int(order.Uint32(b[4:])) && int(order.Uint32(ent[8:])) != off {
				todo = append(todo, int(order.Uint32(ent[8:])))
				continue
			}
			if !slices.Contains([]uint16{270, 700, 0x9286, 0x9c9b, 0x9c9c, 0x9c9e, 0x9c9f}, id) {
				continue
			}
			size := int(order.Uint32(ent[4:]))
			if size <= 4 || size > len(b) {
				continue
			}
			at := int(order.Uint32(ent[8:]))
			if at+size > len(b) {
				continue
			}
			v := b[at : at+size]
			switch {
			case id == 700:
				names.xmp(v)
			case id >= 0x9c9b:
				names.caption(personUTF(v, true))
			case id == 0x9286 && len(v) > 8 && string(v[:7]) == "UNICODE":
				names.caption(personUTF(v[8:], v[8] == 0xff || v[8] != 0xfe && order == binary.LittleEndian))
			default:
				names.caption(personText(bytes.TrimPrefix(v, []byte("ASCII\x00\x00\x00"))))
			}
		}
	}
}
func (names *photoNames) pngText(kind string, data []byte) {
	if kind == "eXIf" {
		names.exif(data)
		return
	}
	key, v, found := bytes.Cut(data, []byte{0})
	if !found {
		return
	}
	compressed := kind == "zTXt"
	if kind == "iTXt" {
		if len(v) < 2 || v[0] > 1 || v[1] != 0 {
			return
		}
		compressed = v[0] == 1
		v = v[2:]
		for range 2 {
			_, v, found = bytes.Cut(v, []byte{0})
			if !found {
				return
			}
		}
	} else if compressed {
		if len(v) == 0 || v[0] != 0 {
			return
		}
		v = v[1:]
	}
	if compressed {
		z, e := zlib.NewReader(bytes.NewReader(v))
		if e != nil {
			return
		}
		defer z.Close()
		v, e = io.ReadAll(io.LimitReader(z, maxPersonPacket+1))
		if e != nil || len(v) > maxPersonPacket {
			return
		}
	}
	label := strings.ToLower(personText(key))
	switch label {
	case "xml:com.adobe.xmp", "xmp":
		names.xmp(v)
	case "personinimage", "people", "person", "姓名", "人物", "persondisplayname", "人物姓名":
		names.list(personText(v), "PNG")
	case "subject", "description", "comment", "title", "keywords":
		names.caption(personText(v))
	}
}

func (names *photoNames) embedded(r io.ReadSeeker) {
	var start [8]byte
	if _, e := io.ReadFull(r, start[:]); e != nil {
		return
	}
	png := string(start[:]) == "\x89PNG\r\n\x1a\n"
	if !png {
		if start[0] != 255 || start[1] != 216 {
			return
		}
		r.Seek(2, io.SeekStart)
	}
	budget := maxPersonPacket * 2
	for range 2048 {
		var head [8]byte
		n, extra, kind := 0, 0, ""
		if png {
			if _, e := io.ReadFull(r, head[:]); e != nil {
				return
			}
			n, kind, extra = int(binary.BigEndian.Uint32(head[:])), string(head[4:]), 4
			if kind == "IEND" {
				return
			}
		} else {
			if _, e := io.ReadFull(r, head[:4]); e != nil || head[0] != 255 || head[1] == 218 || head[1] == 217 {
				return
			}
			n = int(binary.BigEndian.Uint16(head[2:])) - 2
			if n < 0 {
				return
			}
			if head[1] == 225 {
				kind = "APP1"
			}
			if head[1] == 254 {
				kind = "COM"
			}
		}
		if !slices.Contains([]string{"APP1", "COM", "iTXt", "zTXt", "tEXt", "eXIf"}, kind) || n > maxPersonPacket {
			if _, e := r.Seek(int64(n+extra), io.SeekCurrent); e != nil {
				return
			}
			continue
		}
		budget -= n
		if budget < 0 {
			return
		}
		data := make([]byte, n)
		if _, e := io.ReadFull(r, data); e != nil {
			return
		}
		if extra > 0 {
			r.Seek(int64(extra), io.SeekCurrent)
		}
		switch kind {
		case "APP1":
			if bytes.HasPrefix(data, []byte("Exif\x00\x00")) {
				names.exif(data[6:])
			} else if bytes.HasPrefix(data, []byte("http://ns.adobe.com/xap/1.0/\x00")) {
				names.xmp(data[29:])
			}
		case "COM":
			names.caption(personText(data))
		default:
			names.pngText(kind, data)
		}
	}
}
func peopleSidecars(path string) []string {
	return []string{path + ".xmp", strings.TrimSuffix(path, filepath.Ext(path)) + ".xmp"}
}
func peopleMetadata(path string) (names photoNames) {
	if !privacyLocalPath(path) || vaultHidden(path) {
		return
	}
	if st, e := os.Lstat(path); e != nil || !st.Mode().IsRegular() {
		return
	}
	if f, e := os.Open(path); e == nil {
		names.embedded(f)
		f.Close()
	}
	for _, file := range peopleSidecars(path) {
		if !privacyLocalPath(file) || vaultHidden(file) {
			continue
		}
		if info, e := os.Lstat(file); e == nil && info.Mode().IsRegular() && info.Size() <= maxPersonPacket {
			if f, e := os.Open(file); e == nil {
				b, e := io.ReadAll(io.LimitReader(f, maxPersonPacket+1))
				f.Close()
				if e == nil {
					names.xmp(b)
				}
			}
		}
	}
	return
}
