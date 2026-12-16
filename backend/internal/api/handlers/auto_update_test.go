package handlers

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// A clone one commit behind its origin, with no updater script, so a check
// that decides to update reports that it could not start the job.
func behindClone(t *testing.T) (work, remoteHead string) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	src := filepath.Join(root, "src")
	os.MkdirAll(src, 0755)
	gitT(t, src, "init", "-q", "-b", "release/v9")
	os.WriteFile(filepath.Join(src, "a.txt"), []byte("1"), 0644)
	gitT(t, src, "add", "a.txt")
	gitT(t, src, "commit", "-qm", "one")
	gitT(t, root, "clone", "-q", "--bare", src, "origin.git")
	work = filepath.Join(root, "work")
	gitT(t, root, "clone", "-q", "origin.git", "work")
	os.WriteFile(filepath.Join(src, "a.txt"), []byte("2"), 0644)
	gitT(t, src, "commit", "-qam", "two")
	gitT(t, src, "push", "-q", filepath.Join(root, "origin.git"), "release/v9")
	return work, gitT(t, src, "rev-parse", "HEAD")
}

func resetAuto() {
	autoMu.Lock()
	autoState = autoUpdateState{}
	autoMu.Unlock()
	lastPlayback.Delete("t")
}

func lastResult() string {
	autoMu.Lock()
	defer autoMu.Unlock()
	return autoState.LastResult
}

func TestAutoUpdateTick(t *testing.T) {
	work, head := behindClone(t)
	t.Chdir(work)
	t.Setenv("HOMEFLIX_AUTO_UPDATE", "")
	defer resetAuto()

	resetAuto()
	autoUpdateTick()
	if got := lastResult(); !strings.Contains(got, "could not start the update") {
		t.Fatalf("behind: %q", got)
	}

	// Someone is watching: wait.
	resetAuto()
	lastPlayback.Store("t", time.Now().UnixNano())
	autoUpdateTick()
	if got := lastResult(); !strings.Contains(got, "waiting until nobody is watching") {
		t.Fatalf("watching: %q", got)
	}
	// ...but not forever.
	autoMu.Lock()
	autoState.waitingSince = time.Now().Add(-autoPlaybackMaxWait - time.Minute)
	autoMu.Unlock()
	autoUpdateTick()
	if got := lastResult(); !strings.Contains(got, "could not start the update") {
		t.Fatalf("waited long enough: %q", got)
	}

	// The last update of this commit failed: wait for a newer one.
	resetAuto()
	writeUpdateStatus(filepath.Join(work, ".update-status.json"), map[string]interface{}{"state": "error", "phase": "failed", "target": head})
	autoUpdateTick()
	if got := lastResult(); !strings.Contains(got, "waiting for a newer commit") {
		t.Fatalf("failed before: %q", got)
	}
	os.Remove(filepath.Join(work, ".update-status.json"))

	// Hand edits block it.
	resetAuto()
	os.WriteFile(filepath.Join(work, "a.txt"), []byte("edited"), 0644)
	autoUpdateTick()
	if got := lastResult(); !strings.Contains(got, "changed by hand") || !strings.Contains(got, "a.txt") {
		t.Fatalf("dirty: %q", got)
	}
	gitT(t, work, "checkout", "--", "a.txt")

	// Off in Settings, and by the environment.
	os.WriteFile(filepath.Join(work, ".auto-update.json"), []byte(`{"enabled":false,"interval_minutes":1}`), 0644)
	if s := LoadAutoUpdateSettings(); s.Enabled || s.IntervalMinutes != 5 {
		t.Fatalf("settings %+v", s)
	}
	autoUpdateTick()
	if got := lastResult(); got != "off in Settings" {
		t.Fatalf("off: %q", got)
	}
	os.Remove(filepath.Join(work, ".auto-update.json"))
	t.Setenv("HOMEFLIX_AUTO_UPDATE", "off")
	if AutoUpdateOn() {
		t.Fatal("env off ignored")
	}
	t.Setenv("HOMEFLIX_AUTO_UPDATE", "")

	// Up to date.
	gitT(t, work, "merge", "-q", "--ff-only", "origin/release/v9")
	resetAuto()
	autoUpdateTick()
	if got := lastResult(); got != "up to date" {
		t.Fatalf("up to date: %q", got)
	}
}
