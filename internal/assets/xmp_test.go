package assets

import (
	"bytes"
	"testing"
)

func TestMarkPacket(t *testing.T) {
	for stars := -1; stars <= 5; stars++ {
		for c := range colors {
			m := Mark{stars, c}
			b, err := m.Packet()
			got, e := Parse(b)
			if err != nil || e != nil || got != m || !Owned(b) {
				t.Fatal(m, got, err, e)
			}
		}
	}
	if _, e := (Mark{6, 0}).Packet(); e == nil {
		t.Fatal("invalid rating")
	}
}
func TestForeignPacket(t *testing.T) {
	raw := []byte(`<r:RDF xmlns:r="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><r:Description xmlns:a="http://ns.adobe.com/xap/1.0/" xmlns:foreign="urn:metadata" foreign:Favorite="Yes"><a:Rating>4</a:Rating><a:Label>Purple</a:Label></r:Description></r:RDF>`)
	got, e := Parse(raw)
	if e != nil || got != (Mark{4, 5}) || Owned(raw) {
		t.Fatal(got, e)
	}
	for _, b := range [][]byte{
		bytes.ReplaceAll(raw, []byte("Purple"), []byte("Custom")),
		bytes.ReplaceAll(raw, []byte(">4<"), []byte(">7<")),
		bytes.ReplaceAll(raw, []byte("a:Rating>4"), []byte("a:Rating>2</a:Rating><a:Rating>3")),
		append([]byte("<!DOCTYPE evil>"), raw...), raw[:80], make([]byte, MaxPacket+1),
	} {
		if _, err := Parse(b); err == nil {
			t.Fatal("accepted malformed/ambiguous packet")
		}
	}
}
