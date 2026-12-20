package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unsafe"
)

type chineseImageSession struct{ *clipSession }

func newChineseImage(dir string) (*chineseImageSession, error) {
	path := filepath.Join(dir, kitImage.name)
	if err := verifyKitFile(path, kitImage); err != nil {
		return nil, err
	}
	engine, err := newClipSession(path)
	if err != nil {
		return nil, err
	}
	return &chineseImageSession{engine}, nil
}

func (s *chineseImageSession) image(path string) (out [1024]float32, err error) {
	input, err := kitPixels(path, [3]float32{.48145466, .4578275, .40821073}, [3]float32{.26862954, .26130258, .27577711})
	if err != nil {
		return
	}
	err = s.runInto(out[:], "embedding", input)
	if err == nil {
		err = normalizeModelVector(out[:])
	}
	return
}

func chineseQuery(dir, text string) (out [1024]float32, err error) {
	table := filepath.Join(dir, kitVocab.name)
	if err = verifyKitFile(table, kitVocab); err != nil {
		return
	}
	data, err := os.ReadFile(table)
	if err != nil {
		return
	}
	vocab := make(map[string]int64, 21128)
	for i, line := range strings.Split(string(data), "\n") {
		vocab[strings.TrimSpace(line)] = int64(i)
	}
	ids, err := cnTokenize(text, vocab)
	if err != nil {
		return
	}
	path := filepath.Join(dir, kitText.name)
	if err = verifyKitFile(path, kitText); err != nil {
		return
	}
	s, err := newClipSession(path)
	if err != nil {
		return
	}
	defer s.close()
	err = s.runInto(out[:], "embedding", clipInput{"tokens", unsafe.Pointer(&ids[0]), uintptr(len(ids) * 8), 7, []int64{52}})
	if err == nil {
		err = normalizeModelVector(out[:])
	}
	return
}

// RBT3 uses lowercased BERT WordPiece with [CLS], at most 50 tokens,
// [SEP] and zero padding. Only whole words may contain [UNK].
func cnTokenize(text string, vocab map[string]int64) (ids [52]int64, err error) {
	ids[0] = vocab["[CLS]"]
	count := 1
	var word []rune
	flush := func() {
		if len(word) == 0 || count >= 51 {
			return
		}
		start := count
		for i := 0; i < len(word) && count < 51; {
			found := false
			if len(word) <= 200 {
				for j := len(word); j > i; j-- {
					token := string(word[i:j])
					if i != 0 {
						token = "##" + token
					}
					if id, ok := vocab[token]; ok {
						ids[count] = id
						count++
						found = true
						i = j
						break
					}
				}
			}
			if !found {
				clear(ids[start:count])
				ids[start] = vocab["[UNK]"]
				count = start + 1
				break
			}
		}
		word = word[:0]
	}
	for _, c := range text {
		if count >= 51 {
			break
		}
		switch {
		case unicode.IsSpace(c):
			flush()
		case unicode.IsControl(c) || unicode.Is(unicode.Cf, c) || unicode.Is(unicode.Mn, c) || c == '\uFFFD':
			continue
		case unicode.Is(unicode.Han, c) || unicode.IsPunct(c) || c < 128 && !unicode.IsLetter(c) && !unicode.IsDigit(c):
			flush()
			word = append(word, c)
			flush()
		default:
			if len(word) < 201 {
				word = append(word, unicode.ToLower(c))
			}
		}
	}
	flush()
	if count == 1 {
		return ids, errors.New("请输入要查找的图片内容。")
	}
	ids[count] = vocab["[SEP]"]
	return
}
