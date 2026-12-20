package desktop

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMediaRealDecoding(t *testing.T) {
	for _, name := range []string{"bars.mp4", "bars.webm"} {
		t.Run(name, func(t *testing.T) {
			path, err := filepath.Abs(fixturePath("testdata", "media", name))
			if err != nil {
				t.Fatal(err)
			}
			result := make(chan error, 1)
			go func() {
				result <- func() error {
					if err := mediaCodecStart(); err != nil {
						return err
					}
					defer mediaCodecStop()
					d, err := decodeVideo(path)
					if err != nil {
						return err
					}
					defer d.reader.release()
					var data []byte
					var last time.Duration
					var first [32]byte
					for i := 0; i < 6; i++ {
						frame, e := d.read(data)
						if e != nil {
							return e
						}
						if frame.w != 96 || frame.h != 64 || len(frame.data) != 96*64*4 {
							return fmt.Errorf("invalid frame %d: %dx%d", i, frame.w, frame.h)
						}
						if i == 0 {
							first = sha256.Sum256(frame.data)
						} else if frame.stamp <= last || first == sha256.Sum256(frame.data) {
							return fmt.Errorf("stale frame %d", i)
						}
						data = frame.data
						last = frame.stamp
					}
					if _, err := d.read(data); !errors.Is(err, io.EOF) {
						return fmt.Errorf("EOF expected, got %v", err)
					}
					return nil
				}()
			}()
			select {
			case err := <-result:
				if err != nil {
					requireMediaCodec(t, name, err)
					t.Fatal(err)
				}
			case <-time.After(18 * time.Second):
				t.Fatal("decoder stalled")
			}
		})
	}
}

func requireMediaCodec(t *testing.T, name string, err error) {
	t.Helper()
	// Windows Server images may lack the optional WebM decoder. Continue
	// exercising MP4 and fail on every other decoding or playback error.
	if name == "bars.webm" && err != nil && strings.Contains(err.Error(), "0xC00D5212") {
		t.Skip("WebM decoder unavailable (MF_E_TOPO_CODEC_NOT_FOUND)")
	}
}
