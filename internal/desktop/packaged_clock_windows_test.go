//go:build packaged && clockcheck

package desktop

import "testing"

func TestPackagedClock(t *testing.T) {
	runPackagedPreview(t, true)
}
