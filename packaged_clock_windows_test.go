//go:build packaged && clockcheck

package main

import "testing"

func TestPackagedClock(t *testing.T) {
	runPackagedPreview(t, true)
}
