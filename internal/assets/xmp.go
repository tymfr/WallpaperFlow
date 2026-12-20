// Package assets handles portable Adobe XMP ratings and colour labels.
package assets

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const MaxPacket = 4 << 20
const xmpNS = "http://ns.adobe.com/xap/1.0/"
const rdfNS = "http://www.w3.org/1999/02/22-rdf-syntax-ns#"

type Mark struct {
	Stars int
	Color int
}

var colors = [...]string{"", "Red", "Yellow", "Green", "Blue", "Purple"}

func (m Mark) Valid() bool {
	return m.Stars >= -1 && m.Stars <= 5 && m.Color >= 0 && m.Color < len(colors)
}

var ErrUnsupported = errors.New("unsupported or ambiguous XMP rating/label")

func (m Mark) Packet() ([]byte, error) {
	if !m.Valid() {
		return nil, ErrUnsupported
	}
	return []byte(fmt.Sprintf("<x:xmpmeta xmlns:x=\"adobe:ns:meta/\">\n <rdf:RDF xmlns:rdf=\"%s\">\n  <rdf:Description rdf:about=\"\" xmlns:xmp=\"%s\" xmp:Rating=\"%d\" xmp:Label=\"%s\"/>\n </rdf:RDF>\n</x:xmpmeta>\n", rdfNS, xmpNS, m.Stars, colors[m.Color])), nil
}

// Parse only the two standard properties of the described photo. Never
// interpret keywords, paths, nested thumbnail descriptions or arbitrary XML.
func Parse(b []byte) (Mark, error) { return Merge(b, Mark{}) }

// Merge leaves unspecified fields at the caller's previous values.
func Merge(b []byte, mark Mark) (Mark, error) {
	if !mark.Valid() {
		return Mark{}, ErrUnsupported
	}
	if len(b) > MaxPacket {
		return mark, ErrUnsupported
	}
	d := xml.NewDecoder(bytes.NewReader(b))
	var depth, desc, rdf, roots int
	present := map[string]bool{}
	set := func(name, value string) error {
		if present[name] {
			return ErrUnsupported
		}
		present[name] = true
		value = strings.TrimSpace(value)
		switch name {
		case "Rating":
			n, err := strconv.Atoi(value)
			if err != nil || n < -1 || n > 5 {
				return ErrUnsupported
			}
			mark.Stars = n
		case "Label":
			for i, c := range colors {
				if strings.EqualFold(value, c) || value == [...]string{"", "红色", "黄色", "绿色", "蓝色", "紫色"}[i] {
					mark.Color = i
					return nil
				}
			}
			return ErrUnsupported
		}
		return nil
	}
	property := func(n xml.Name) bool { return n.Space == xmpNS && (n.Local == "Rating" || n.Local == "Label") }
	for {
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Mark{}, ErrUnsupported
		}
		switch tok := t.(type) {
		case xml.Directive:
			return Mark{}, ErrUnsupported
		case xml.StartElement:
			if depth == 0 {
				roots++
			}
			depth++
			if depth > 64 || roots > 1 {
				return Mark{}, ErrUnsupported
			}
			if depth <= 2 && tok.Name == (xml.Name{Space: rdfNS, Local: "RDF"}) {
				rdf = depth
			}
			if rdf != 0 && depth == rdf+1 && tok.Name == (xml.Name{Space: rdfNS, Local: "Description"}) {
				desc = depth
				for _, a := range tok.Attr {
					if property(a.Name) {
						if e := set(a.Name.Local, a.Value); e != nil {
							return Mark{}, e
						}
					}
				}
			} else if desc != 0 && depth == desc+1 && property(tok.Name) {
				var value string
				if d.DecodeElement(&value, &tok) != nil || set(tok.Name.Local, value) != nil {
					return Mark{}, ErrUnsupported
				}
				depth--
			}
		case xml.EndElement:
			if depth == desc {
				desc = 0
			}
			if depth == rdf {
				rdf = 0
			}
			depth--
		}
	}
	if len(present) == 0 || depth != 0 {
		return Mark{}, ErrUnsupported
	}
	return mark, nil
}

// Owned protects sidecars edited by other applications, including unrecognised
// namespaces. A readable rating alone is not evidence that we own a document.
func Owned(b []byte) bool {
	m, err := Parse(b)
	if err != nil {
		return false
	}
	data, _ := m.Packet()
	return bytes.Equal(b, data)
}
