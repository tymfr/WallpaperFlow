package release

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const patchID = "WFDELTA1"
const maxInstaller = 128 << 20

var badDelta = errors.New("增量包校验失败")

// Content-defined boundaries let the next matching block resynchronize
// after insertions. Only the publisher builds the index, never the client.
func chunks(data []byte, visit func(int, []byte)) {
	start := 0
	var h uint64
	for i, b := range data {
		h = h*2 + (uint64(b)+1)*0x9e3779b185ebca87
		n := i + 1 - start
		if n >= 16384 || i+1 == len(data) || n >= 1024 && h&4095 == 0 {
			visit(start, data[start:i+1])
			start = i + 1
			h = 0
		}
	}
}

// MakeDelta emits copy ranges or literals. A patch carries no filenames,
// executable instructions or settings. The complete target hash comes
// from the release metadata independently of the patch.
func MakeDelta(base, target []byte) ([]byte, error) {
	if len(base) == 0 || len(target) == 0 || len(base) > maxInstaller || len(target) > maxInstaller {
		return nil, badDelta
	}
	index := map[[32]byte]int{}
	chunks(base, func(i int, b []byte) { index[sha256.Sum256(b)] = i })
	var out bytes.Buffer
	out.WriteString(patchID)
	digest := sha256.Sum256(base)
	out.Write(digest[:])
	chunks(target, func(_ int, b []byte) {
		var head [8]byte
		pos, ok := index[sha256.Sum256(b)]
		if ok {
			binary.LittleEndian.PutUint32(head[:], uint32(pos+1))
		}
		binary.LittleEndian.PutUint32(head[4:], uint32(len(b)))
		out.Write(head[:])
		if !ok {
			out.Write(b)
		}
	})
	return out.Bytes(), nil
}

// ApplyDelta streams into a temporary file; the caller publishes only after
// successful verification. Limits also apply to untrusted range records.
func ApplyDelta(ctx context.Context, base io.ReadSeeker, patch io.Reader, dst io.Writer, size int64, expected string) error {
	if size <= 0 || size > maxInstaller {
		return badDelta
	}
	var header [40]byte
	if _, err := io.ReadFull(patch, header[:]); err != nil || string(header[:8]) != patchID {
		return badDelta
	}
	sum := sha256.New()
	length, err := io.Copy(sum, io.LimitReader(base, maxInstaller+1))
	if err != nil || length > maxInstaller || !bytes.Equal(sum.Sum(nil), header[8:]) {
		return badDelta
	}
	sum.Reset()
	out := io.MultiWriter(dst, sum)
	var rec [8]byte
	var buf [16384]byte
	for remain := size; remain > 0; {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, err = io.ReadFull(patch, rec[:]); err != nil {
			return badDelta
		}
		offset := int64(binary.LittleEndian.Uint32(rec[:])) - 1
		n := int64(binary.LittleEndian.Uint32(rec[4:]))
		if n <= 0 || n > remain || n > int64(len(buf)) || n < 1024 && n != remain {
			return badDelta
		}
		src := patch
		if offset >= 0 {
			if offset+n > length {
				return badDelta
			}
			if _, err = base.Seek(offset, io.SeekStart); err != nil {
				return err
			}
			src = base
		}
		if _, err = io.ReadFull(src, buf[:n]); err != nil {
			return badDelta
		}
		if _, err = out.Write(buf[:n]); err != nil {
			return err
		}
		remain -= n
	}
	if _, err = io.ReadFull(patch, buf[:1]); err != io.EOF || fmt.Sprintf("%x", sum.Sum(nil)) != expected {
		return badDelta
	}
	return nil
}
