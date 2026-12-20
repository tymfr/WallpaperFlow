//go:build recoverycheck

package desktop

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The parent owns all fixtures. A child exits without defer/Close at two
// deterministic boundaries in jobEngine.run, using the real publish and
// persistence operations and the same on-disk task across both processes.
func TestCurationProcessRecovery(t *testing.T) {
	if phase := os.Getenv("WF_FIXTURE_CRASH_PHASE"); phase != "" {
		crashAtJobBoundary(t, phase)
		t.Fatal("fixture missed the crash boundary")
	}
	base, s := jobsFixture(t)
	s.Source = filepath.Join(base, "图片库")
	current.Directories = []string{s.Source}
	s.Destination = curatedDir(current.Directories)
	srcHash := map[string][32]byte{}
	for i, n := range []byte{11, 12, 13, 14, 14, 16} {
		p := curationFixture(t, s.Source, fmt.Sprintf("%02d.png", i+1), n)
		srcHash[filepath.Base(p)] = sha256.Sum256(curationBytes(t, p))
	}
	conflict := curationFixture(t, s.Destination, "01.png", 42)
	original := sha256.Sum256(curationBytes(t, conflict))
	identical := curationFixture(t, s.Destination, "06.png", 16)
	if sha256.Sum256(curationBytes(t, identical)) != srcHash["06.png"] {
		t.Fatal("bad fixture")
	}
	id, err := jobs.enqueue(s)
	if err != nil {
		t.Fatal(err)
	}
	jobsStop()

	// Verify hashes and identities, including the pre-existing same-name files.
	// A second copy with the same bytes would also violate the expected count.
	prior := map[string]os.FileInfo{}
	verify := func(want map[string][32]byte) {
		t.Helper()
		entries, err := os.ReadDir(s.Destination)
		if err != nil || len(entries) != len(want) {
			t.Fatal("unexpected output set", len(entries), len(want), err)
		}
		for _, entry := range entries {
			path := filepath.Join(s.Destination, entry.Name())
			if got := sha256.Sum256(curationBytes(t, path)); got != want[entry.Name()] {
				t.Fatalf("content mismatch for %s", entry.Name())
			}
			info, err := entry.Info()
			if err != nil {
				t.Fatal(err)
			}
			if old := prior[path]; old != nil && (!os.SameFile(old, info) || old.ModTime() != info.ModTime()) {
				t.Fatalf("existing output replaced: %s", entry.Name())
			}
			prior[path] = info
		}
		for name, hash := range srcHash {
			if sha256.Sum256(curationBytes(t, filepath.Join(s.Source, name))) != hash {
				t.Fatalf("source changed: %s", name)
			}
		}
	}
	want := map[string][32]byte{"01.png": original, "06.png": srcHash["06.png"]}
	verify(want)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for i, phase := range []string{"published", "uncommitted"} {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestCurationProcessRecovery$", "-test.timeout=25s")
		cmd.Dir = base
		cmd.Env = append(os.Environ(), "LOCALAPPDATA="+base, "WF_FIXTURE_CRASH_PHASE="+phase, "WF_FIXTURE_CRASH_ID="+id)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		out, runErr := cmd.CombinedOutput()
		cancel()
		var exit *exec.ExitError
		if !errors.As(runErr, &exit) || exit.ExitCode() != 73 {
			t.Fatalf("%s helper: %v %s", phase, runErr, out)
		}
		var book taskBook
		if err := readJSON("jobs.json", &book); err != nil || len(book.List) != 1 || book.List[0].ID != id || book.List[0].State != jobRunning {
			t.Fatal("missing interrupted task", err)
		}
		want["01 (2).png"] = srcHash["01.png"]
		want["02.png"] = srcHash["02.png"]
		if i == 1 {
			want["03.png"] = srcHash["03.png"]
		}
		verify(want)
		verifyCrashReport(t, base, id, i+1)
		t.Logf("%s: child stopped, %d complete files, %d durable report rows", phase, len(want), i+1)
	}

	jobs = jobsState{}
	jobsStart()
	if j := jobs.find(id); j == nil || j.State != jobQueued {
		t.Fatal("not queued for recovery", j)
	}
	jobWait(t, id, jobDone)
	stats := jobs.find(id).Stats
	if stats.Scanned != 6 || stats.Skipped != 2 || stats.Copied != 1 || stats.Failed != 0 {
		t.Fatal("unexpected recovery statistics", stats)
	}
	want["04.png"] = srcHash["04.png"]
	verify(want)
	jobsStop()
	verifyCrashReport(t, base, id, 6)
	jobsStart()
	jobsTick()
	if j := jobs.find(id); j == nil || j.State != jobDone || jobs.worker != nil {
		t.Fatal("completed job ran again")
	}
	verify(want)
	t.Log("recovered all six records, one outstanding copy, originals and previous file identities preserved")
}

func verifyCrashReport(t *testing.T, base, id string, count int) {
	t.Helper()
	db, err := openJobData(base)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	var state string
	if err = db.query("PRAGMA integrity_check", func(s string) { state = s }); err != nil || state != "ok" {
		t.Fatal("corrupt database", state, err)
	}
	var got string
	if err = db.query("SELECT COUNT(*) FROM reports WHERE job=?", func(s string) { got = s }, id); err != nil || got != fmt.Sprint(count) {
		t.Fatal("unexpected committed records", got, count, err)
	}
}

func crashAtJobBoundary(t *testing.T, phase string) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	base, err := os.Getwd()
	if err != nil || !strings.EqualFold(base, os.Getenv("LOCALAPPDATA")) || !pathUnder(base, []string{os.TempDir()}) {
		t.Fatal("invalid test directory")
	}
	appBase = base
	jobsStart()
	id := os.Getenv("WF_FIXTURE_CRASH_ID")
	j := jobs.find(id)
	if j == nil || j.State != jobQueued || j.Spec.Source != filepath.Join(base, "图片库") || j.Spec.Destination != filepath.Join(base, "图片库", "甄选") {
		t.Fatal("invalid interrupted fixture")
	}
	j.State = jobRunning
	if err = jobs.save(); err != nil {
		t.Fatal(err)
	}
	if _, err = initGraphics(); err != nil {
		t.Fatal(err)
	}
	db, err := openJobData(base)
	if err != nil {
		t.Fatal(err)
	}
	screens := []renderSize{{320, 180}}
	engine := jobEngine{ctx: context.Background(), w: &jobWork{id: id}, spec: j.Spec, data: db, screens: screens, rules: jobRulesKey(j.Spec, screens), index: curationIndex{pending: map[int64][]string{}, seen: map[string]string{}}}
	files, err := engine.collect()
	if err != nil || len(files) != 6 {
		t.Fatal("expected six sources and excluded destination", len(files), err)
	}
	boundary := 1
	if phase == "uncommitted" {
		boundary = 2
	} else if phase != "published" {
		t.Fatal("unknown phase")
	}
	for index, item := range files[:boundary+1] {
		r := jobRecord{Rules: engine.rules, Source: jobFile{Path: item.path}}
		if err = engine.inspect(item.path, &r); err != nil {
			t.Fatal(err)
		}
		if r.Reason == resultCandidate {
			if err = engine.publish(&r); err != nil {
				t.Fatal(err)
			}
		}
		if index == boundary {
			if r.Reason != resultCopy || r.Target.Path == "" {
				t.Fatal("expected a published file", r.Reason)
			}
			if phase == "published" {
				os.Exit(73)
			}
			if err = db.query("BEGIN", nil); err != nil {
				t.Fatal(err)
			}
		}
		if err = engine.record(r, nil); err != nil {
			t.Fatal(err)
		}
		if index == boundary {
			os.Exit(73)
		}
	}
}
