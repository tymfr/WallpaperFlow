package art

import (
	_ "embed"
	"encoding/binary"
	"errors"
)

//go:embed WallpaperFlow.ico
var icon []byte

type IconFrame struct {
	Size int
	PNG  []byte
}

// IconFrames exposes the PNG resources from the master ICO, in ascending
// size order. The ICO format represents 256 pixels with a zero dimension.
func IconFrames() ([]IconFrame, error) {
	sizes := [...]int{16, 20, 24, 32, 40, 48, 64, 128, 256}
	le := binary.LittleEndian
	invalid := errors.New("invalid WallpaperFlow.ico")
	if len(icon) < 6+16*len(sizes) || le.Uint32(icon) != 0x10000 || int(le.Uint16(icon[4:])) != len(sizes) {
		return nil, invalid
	}
	frames := make([]IconFrame, len(sizes))
	for i, n := range sizes {
		d := icon[6+16*i:]
		start, length := int(le.Uint32(d[12:])), int(le.Uint32(d[8:]))
		if d[0] != byte(n) || d[1] != byte(n) || le.Uint16(d[6:]) != 32 || length <= 0 || start < 0 || start > len(icon)-length {
			return nil, invalid
		}
		frames[i] = IconFrame{n, icon[start : start+length]}
	}
	return frames, nil
}
