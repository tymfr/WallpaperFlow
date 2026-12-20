package release

import "slices"

// Older compares stable and beta build numbers using the same validation
// and ordering as ReadManifest. Unknown versions cannot be launched.
func Older(candidate, current string) bool {
	a, err := version(candidate)
	if err != nil {
		return false
	}
	b, err := version(current)
	return err == nil && slices.Compare(a[:], b[:]) < 0
}
