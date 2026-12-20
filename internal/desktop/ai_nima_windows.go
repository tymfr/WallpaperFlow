package desktop

import (
	"errors"
	"math"
	"unsafe"
)

type nimaSession struct{ *clipSession }

func newNima(path string) (*nimaSession, error) {
	if err := verifyKitFile(path, kitNima); err != nil {
		return nil, err
	}
	engine, err := newClipSession(path)
	if err != nil {
		return nil, err
	}
	return &nimaSession{engine}, nil
}

// The training pipelines for both NIMA and CN-CLIP resize the full image,
// including the edges that are lost in the standard CLIP square crop.
func kitPixels(path string, mean, std [3]float32) (clipInput, error) {
	img, err := renderOpen(path, true)
	if err != nil {
		return clipInput{}, err
	}
	defer img.close()
	const side = 224
	sample, err := renderSample(img, img.size.box(), renderSize{side, side})
	if err != nil {
		return clipInput{}, err
	}
	return kitInput(sample, mean, std), nil
}
func kitInput(sample []byte, mean, std [3]float32) clipInput {
	const side = 224
	data := make([]float32, 3*side*side)
	for i := range side * side {
		for c := range 3 {
			data[c*side*side+i] = (float32(sample[i*4+2-c])/255 - mean[c]) / std[c]
		}
	}
	return clipInput{"pixels", unsafe.Pointer(&data[0]), uintptr(len(data) * 4), 1, []int64{1, 3, side, side}}
}

func (s *nimaSession) score(path string) (float64, error) {
	half := [3]float32{.5, .5, .5}
	input, err := kitPixels(path, half, half)
	if err != nil {
		return 0, err
	}
	return s.predict(input)
}
func (s *nimaSession) predict(input clipInput) (float64, error) {
	var bins [10]float32
	if err := s.runInto(bins[:], "ratings", input); err != nil {
		return 0, err
	}
	return nimaRating(bins)
}

// Map the expected rating on 1..10 to 0..100. A uniform distribution is 50.
func nimaRating(bins [10]float32) (float64, error) {
	var sum, weighted float64
	for i, p := range bins {
		if p < 0 || math.IsNaN(float64(p)) || p > 1 {
			return 0, errors.New("NIMA 评分无效。")
		}
		sum += float64(p)
		weighted += float64(i) * float64(p)
	}
	if math.Abs(sum-1) > 1e-4 {
		return 0, errors.New("NIMA 评分分布无效。")
	}
	return min(100, weighted*100/(9*sum)), nil
}
