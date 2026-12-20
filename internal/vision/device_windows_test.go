package vision

import "testing"

func TestDeviceIntegration(t *testing.T) {
	d := Inspect()
	if d.Threads < 1 || d.CPU == "" || d.Total == 0 || d.Available > d.Total || d.WorkingSet == 0 {
		t.Fatal("incomplete system information")
	}
	for _, g := range d.GPUs {
		if g.Name == "" {
			t.Fatal("empty adapter")
		}
	}
	t.Logf("available adapters: %d", len(d.GPUs))
}
