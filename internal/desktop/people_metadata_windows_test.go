package desktop

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

func requireMetadataNames(t *testing.T, names photoNames, expected ...string) {
	t.Helper()
	if len(names) != len(expected) {
		t.Fatalf("got %+v want %q", names, expected)
	}
	for i, n := range names {
		if n.Name != expected[i] {
			t.Fatalf("got %+v want %q", names, expected)
		}
	}
}

func TestPeopleMetadataXMLScopes(t *testing.T) {
	var names photoNames
	x := `<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns:ip="http://iptc.org/std/Iptc4xmpExt/2008-02-29/" xmlns:tiff="http://ns.adobe.com/tiff/1.0/" xmlns:dc="http://purl.org/dc/elements/1.1/">
    <rdf:Description ip:PersonInImage="甲；乙" tiff:Model="相机" tiff:Artist="摄影师">
    <ip:PersonInImage><rdf:Bag><rdf:li>甲</rdf:li><rdf:li>Anne Marie</rdf:li></rdf:Bag></ip:PersonInImage>
    <ip:PersonInImageWDetails><rdf:Bag>
        <rdf:li ip:PersonName="丙" ip:PersonId="001"/>
        <rdf:li><rdf:Description><ip:PersonName><rdf:Alt><rdf:li xml:lang="x-default">丁</rdf:li></rdf:Alt></ip:PersonName><ip:PersonDescription>备注</ip:PersonDescription></rdf:Description></rdf:li>
    </rdf:Bag></ip:PersonInImageWDetails>
    <ip:PersonName>非人物字段</ip:PersonName>
    <dc:creator><rdf:Seq><rdf:li>摄影师</rdf:li></rdf:Seq></dc:creator>
    <dc:subject><rdf:Bag><rdf:li>风景</rdf:li><rdf:li>人物：小明；摄影师：小陈</rdf:li></rdf:Bag></dc:subject>
    <dc:description><rdf:Alt><rdf:li>Model Name: Camera 5D</rdf:li></rdf:Alt></dc:description>
    <ip:PersonInImage>戊</ip:PersonInImage>
    </rdf:Description></rdf:RDF>`
	names.xmp([]byte(x))
	requireMetadataNames(t, names, "甲", "乙", "Anne Marie", "丙", "丁", "小明", "戊")
	if names[3].Source != "IPTC" {
		t.Fatal(names)
	}
}

func TestPeopleMetadataRegions(t *testing.T) {
	var names photoNames
	names.xmp([]byte(`<r xmlns:m="http://www.metadataworkinggroup.com/schemas/regions/" xmlns:a="http://ns.adobe.com/xmp/sType/Area#" xmlns:ms="http://ns.microsoft.com/photo/1.2/t/Region#" xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
    <PersonInImage>Ada</PersonInImage>
    <m:Regions><m:RegionList><rdf:Bag>
        <rdf:li m:Type="Face" m:Name="Ada"><m:Area a:x=".45" a:y=".55" a:w=".30" a:h=".20" a:unit="normalized"/></rdf:li>
        <rdf:li m:Type="Pet" m:Name="小猫"/>
        <rdf:li><m:Type>Face</m:Type><m:Name>小夏</m:Name><m:Area><a:x>.5</a:x><a:y>.5</a:y><a:w>.25</a:w><a:h>.25</a:h></m:Area></rdf:li>
    </rdf:Bag></m:RegionList></m:Regions>
    <RegionInfo><Regions><rdf:Bag>
        <rdf:li><ms:Rectangle>.12,.34,.22,.44</ms:Rectangle><ms:PersonDisplayName>小林</ms:PersonDisplayName></rdf:li>
        <rdf:li ms:Rectangle=".5,0,9,9" ms:PersonDisplayName="小叶"/>
    </rdf:Bag></Regions></RegionInfo>
    <ms:PersonDisplayName>小王</ms:PersonDisplayName>
    </r>`))
	requireMetadataNames(t, names, "Ada", "小夏", "小林", "小叶", "小王")
	if names[0].Source != "MWG" || math.Abs(names[0].Area[0]-.3) > .00001 || math.Abs(names[0].Area[1]-.45) > .00001 || names[1].Area[0] != .375 || names[2].Area != [4]float64{.12, .34, .22, .44} || names[2].Source != "Microsoft" || names[3].Area != [4]float64{} || names[4].Source != "Microsoft" {
		t.Fatal(names)
	}
}

func metadataUTF16(s string, order binary.ByteOrder) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, order, utf16.Encode([]rune(s+"\x00")))
	return b.Bytes()
}

func metadataTIFF(order binary.ByteOrder, tag uint16, text []byte) []byte {
	b := make([]byte, 26)
	copy(b, "II")
	if order == binary.BigEndian {
		copy(b, "MM")
	}
	order.PutUint16(b[2:], 42)
	order.PutUint32(b[4:], 8)
	order.PutUint16(b[8:], 1)
	order.PutUint16(b[10:], tag)
	order.PutUint16(b[12:], 1)
	order.PutUint32(b[14:], uint32(len(text)))
	order.PutUint32(b[18:], 26)
	return append(b, text...)
}

func TestPeopleMetadataEXIFAndGBK(t *testing.T) {
	var names photoNames
	// CP936 encoding of a synthetic Chinese name.
	gb := []byte{0xd5, 0xc5, 0xc8, 0xfd}
	names.exif(metadataTIFF(binary.LittleEndian, 270, append([]byte("Person: "), gb...)))
	names.exif(metadataTIFF(binary.BigEndian, 0x9286, append([]byte("UNICODE\x00"), metadataUTF16("出镜：小雨", binary.BigEndian)...)))
	names.exif(metadataTIFF(binary.LittleEndian, 0x9c9e, metadataUTF16("人物：小海,小雪；相机：示例型号", binary.LittleEndian)))
	names.exif(metadataTIFF(binary.LittleEndian, 0x9c9d, metadataUTF16("人物：忽略作者", binary.LittleEndian)))
	names.exif(metadataTIFF(binary.LittleEndian, 272, []byte("Person: FalseCamera")))
	names.exif(metadataTIFF(binary.LittleEndian, 315, []byte("Person: FalseArtist")))
	names.exif(metadataTIFF(binary.LittleEndian, 0x9286, []byte("ASCII\x00\x00\x00Person shown: Test Actor")))
	names.exif(metadataTIFF(binary.LittleEndian, 700, []byte("<PersonInImage>相片人物</PersonInImage>")))
	requireMetadataNames(t, names, "张三", "小雨", "小海", "小雪", "Test Actor", "相片人物")
	var xml photoNames
	xml.xmp([]byte(`<?xml version="1.0" encoding="GBK"?><PersonInImage>` + string(gb) + `</PersonInImage>`))
	requireMetadataNames(t, xml, "张三")
}

func metadataCompressed(b []byte) []byte {
	var v bytes.Buffer
	z := zlib.NewWriter(&v)
	_, _ = z.Write(b)
	_ = z.Close()
	return v.Bytes()
}

func metadataPNG(kind string, data []byte) []byte {
	var out bytes.Buffer
	_ = binary.Write(&out, binary.BigEndian, uint32(len(data)))
	out.WriteString(kind)
	out.Write(data)
	_ = binary.Write(&out, binary.BigEndian, crc32.ChecksumIEEE(out.Bytes()[4:]))
	return out.Bytes()
}
func TestPeopleMetadataPNG(t *testing.T) {
	var out bytes.Buffer
	out.WriteString("\x89PNG\r\n\x1a\n")
	out.Write(metadataPNG("tEXt", []byte("People\x00张三,李四")))
	out.Write(metadataPNG("zTXt", append([]byte("PersonInImage\x00\x00"), metadataCompressed([]byte("王五"))...)))
	out.Write(metadataPNG("iTXt", append([]byte("XML:com.adobe.xmp\x00\x01\x00zh\x00\x00"), metadataCompressed([]byte("<PersonInImage>赵六</PersonInImage>"))...)))
	out.Write(metadataPNG("iTXt", []byte("Description\x00\x00\x00\x00\x00人物：林一")))
	out.Write(metadataPNG("eXIf", metadataTIFF(binary.LittleEndian, 270, []byte("Person: Test B"))))
	out.Write(metadataPNG("tEXt", []byte("Author\x00Person: Artist")))
	out.Write(metadataPNG("IEND", nil))
	var names photoNames
	names.embedded(bytes.NewReader(out.Bytes()))
	requireMetadataNames(t, names, "张三", "李四", "王五", "赵六", "林一", "Test B")
}

func TestPeopleMetadataJPEGAndSidecars(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.jpg")
	var out bytes.Buffer
	out.Write([]byte{255, 216})
	marker := func(tag byte, data []byte) {
		out.Write([]byte{255, tag})
		_ = binary.Write(&out, binary.BigEndian, uint16(2+len(data)))
		out.Write(data)
	}
	marker(225, append([]byte("Exif\x00\x00"), metadataTIFF(binary.LittleEndian, 270, []byte("人物：示例甲"))...))
	marker(225, []byte("http://ns.adobe.com/xap/1.0/\x00<PersonInImage>示例乙</PersonInImage>"))
	marker(254, []byte("人物：示例丙"))
	out.Write([]byte{255, 217})
	if e := os.WriteFile(path, out.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	files := peopleSidecars(path)
	if e := os.WriteFile(files[0], []byte(`<a PersonInImage="示例丁"/>`), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(files[1], metadataUTF16("\ufeff<PersonInImage>示例戊</PersonInImage>", binary.LittleEndian), 0600); e != nil {
		t.Fatal(e)
	}
	requireMetadataNames(t, peopleMetadata(path), "示例甲", "示例乙", "示例丙", "示例丁", "示例戊")
	prior := vaultProtected.Swap(&vaultIndex{paths: map[string]bool{catKey(files[0]): true}})
	defer vaultProtected.Store(prior)
	requireMetadataNames(t, peopleMetadata(path), "示例甲", "示例乙", "示例丙", "示例戊")
	vaultProtected.Store(&vaultIndex{paths: map[string]bool{catKey(path): true}})
	requireMetadataNames(t, peopleMetadata(path))
}

func TestPeopleMetadataRejectMalformed(t *testing.T) {
	var names photoNames
	names.xmp([]byte("<r><PersonInImage>x</PersonInImage>"))
	names.xmp([]byte(strings.Repeat("<r>", 68) + "<PersonInImage>x</PersonInImage>" + strings.Repeat("</r>", 68)))
	names.pngText("zTXt", append([]byte("People\x00\x00"), metadataCompressed(bytes.Repeat([]byte{'x'}, maxPersonPacket+1))...))
	names.pngText("iTXt", []byte("Person\x00\x03\x00\x00\x00bad"))
	names.embedded(bytes.NewReader([]byte{0xff, 0xd8, 0xff, 0xe1, 0, 1, 0, 0}))
	names.exif([]byte("II*\x00\xff\xff\xff\xff"))
	names.caption("摄影师：某人\nModel Name: Camera Pro\n型号：人物\nkeywords: Someone")
	requireMetadataNames(t, names)
}
