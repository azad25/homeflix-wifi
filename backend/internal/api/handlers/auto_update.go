package handlers

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// Automatic updates (docs/AUTO_UPDATE.md, Settings > Updates).
//
// Every interval the server checks its own git branch on origin. When new
// commits are there it runs the same job as Settings > System Update
// (scripts/perform-update.sh --auto): fast-forward pull, Go build, web build
// beside the live one, swap, restart. It skips a check when:
//   - automatic updates are off (Settings, or HOMEFLIX_AUTO_UPDATE=off),
//   - the checkout has local changes or unpushed commits,
//   - an update job is already running,
//   - someone has been watching in the last few minutes (it waits, at most
//     autoPlaybackMaxWait, then updates anyway),
//   - the last automatic update of that same commit failed (it waits for a
//     newer commit; the failed one was rolled back).
// It never switches to another release branch on its own.

const (
	autoUpdateDefaultInterval = 30 * time.Minute
	autoUpdateMinInterval     = 5 * time.Minute
	autoUpdateMaxInterval     = 24 * time.Hour
	autoUpdateFirstCheck      = 3 * time.Minute
	autoPlaybackQuiet         = 10 * time.Minute
	autoPlaybackMaxWait       = 3 * time.Hour
)

// AutoUpdateSettings are kept in .auto-update.json in the repository root.
type AutoUpdateSettings struct {
	Enabled         bool `json:"enabled"`
	IntervalMinutes int  `json:"interval_minutes"`
}

type autoUpdateState struct {
	LastCheck    time.Time `json:"last_check,omitempty"`
	LastResult   string    `json:"last_result,omitempty"`
	LastStarted  time.Time `json:"last_started,omitempty"`
	StartedFor   string    `json:"started_for,omitempty"` // remote commit the last job was started for
	NextCheck    time.Time `json:"next_check,omitempty"`
	waitingSince time.Time
}

var (
	autoMu    sync.Mutex
	autoState autoUpdateState
	autoWake  = make(chan struct{}, 1)
	// lastPlayback is the last time a stream, HLS segment or progress report
	// went through the API (unix nanoseconds).
	lastPlayback sync.Map
)

// envAutoUpdate reports the HOMEFLIX_AUTO_UPDATE override: "off"/"0"/"false"
// turns automatic updates off whatever Settings says.
func envAutoUpdateOff() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("HOMEFLIX_AUTO_UPDATE"))) {
	case "off", "0", "false", "no", "disabled":
		return true
	}
	return false
}

func autoSettingsFile() (string, error) {
	root, _, _, err := updatePaths()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, ".auto-update.json"), nil
}

// LoadAutoUpdateSettings returns the saved settings (on, every 30 minutes,
// when nothing is saved). HOMEFLIX_AUTO_UPDATE_INTERVAL (e.g. "1h") sets the
// default interval.
func LoadAutoUpdateSettings() AutoUpdateSettings {
	def := autoUpdateDefaultInterval
	if d, err := time.ParseDuration(strings.TrimSpace(os.Getenv("HOMEFLIX_AUTO_UPDATE_INTERVAL"))); err == nil {
		def = d
	}
	st := AutoUpdateSettings{Enabled: true, IntervalMinutes: int(clampInterval(def) / time.Minute)}
	if path, err := autoSettingsFile(); err == nil {
		if data, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(data, &st)
		}
	}
	st.IntervalMinutes = int(clampInterval(time.Duration(st.IntervalMinutes)*time.Minute) / time.Minute)
	return st
}

func clampInterval(d time.Duration) time.Duration {
	if d < autoUpdateMinInterval {
		return autoUpdateMinInterval
	}
	if d > autoUpdateMaxInterval {
		return autoUpdateMaxInterval
	}
	return d
}

// AutoUpdateOn reports whether automatic updates are on right now.
func AutoUpdateOn() bool {
	return !envAutoUpdateOff() && LoadAutoUpdateSettings().Enabled
}

// TrackPlayback remembers when someone last streamed, so an automatic update
// never restarts the server in the middle of a film.
func TrackPlayback(c *gin.Context) {
	p := c.Request.URL.Path
	if strings.Contains(p, "/stream/") || strings.Contains(p, "/hls/") || strings.HasSuffix(p, "/stream") ||
		strings.HasPrefix(p, "/api/playback/progress") {
		lastPlayback.Store("t", time.Now().UnixNano())
	}
	c.Next()
}

func playbackWithin(d time.Duration) bool {
	v, ok := lastPlayback.Load("t")
	return ok && time.Since(time.Unix(0, v.(int64))) < d
}

func setAutoResult(msg string) {
	autoMu.Lock()
	autoState.LastCheck = time.Now()
	autoState.LastResult = msg
	autoMu.Unlock()
	log.Printf("🔄 Auto-update: %s", msg)
}

// StartAutoUpdater runs the automatic update checks until ctx ends.
func StartAutoUpdater(ctx context.Context) {
	go func() {
		wait := autoUpdateFirstCheck
		for {
			autoMu.Lock()
			autoState.NextCheck = time.Now().Add(wait)
			autoMu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			case <-autoWake:
			}
			autoUpdateTick()
			wait = time.Duration(LoadAutoUpdateSettings().IntervalMinutes) * time.Minute
			autoMu.Lock()
			if !autoState.waitingSince.IsZero() {
				// Waiting for playback to end: look again soon.
				if wait > 5*time.Minute {
					wait = 5 * time.Minute
				}
			}
			autoMu.Unlock()
		}
	}()
}

func autoUpdateTick() {
	if envAutoUpdateOff() {
		setAutoResult("off (HOMEFLIX_AUTO_UPDATE=off on the server)")
		return
	}
	if !LoadAutoUpdateSettings().Enabled {
		setAutoResult("off in Settings")
		return
	}
	repoRoot, statusFile, logFile, err := updatePaths()
	if err != nil {
		setAutoResult("cannot update: " + err.Error())
		return
	}
	if _, running := updateJobRunning(statusFile); running {
		setAutoResult("an update is already running")
		return
	}
	r := ComputeUpdateCheck()
	if ok, _ := r["ok"].(bool); !ok {
		setAutoResult("check failed: " + toString(r["error"]))
		return
	}
	if fe := toString(r["fetch_error"]); fe != "" {
		setAutoResult("cannot reach GitHub: " + fe)
		return
	}
	behind, _ := r["behind"].(int)
	ahead, _ := r["ahead"].(int)
	remote, _ := r["remote"].(map[string]string)
	target := remote["hash"]
	switch {
	case ahead > 0:
		setAutoResult("skipped: this server has commits that are not on GitHub")
		return
	case dirty(r):
		setAutoResult("skipped: files on the server were changed by hand (" + strings.Join(toStrings(r["dirty_files"]), ", ") + ")")
		return
	case behind == 0:
		autoMu.Lock()
		autoState.waitingSince = time.Time{}
		autoMu.Unlock()
		setAutoResult("up to date")
		return
	}
	// Don't retry a commit whose automatic update failed (it was rolled back).
	autoMu.Lock()
	startedFor := autoState.StartedFor
	autoMu.Unlock()
	if startedFor == "" {
		startedFor = lastJobTarget(statusFile)
	}
	if target != "" && startedFor == target && lastJobFailed(statusFile) {
		setAutoResult("waiting for a newer commit: the update to " + short(target) + " failed and was rolled back (see update-log.txt)")
		return
	}
	if playbackWithin(autoPlaybackQuiet) {
		autoMu.Lock()
		if autoState.waitingSince.IsZero() {
			autoState.waitingSince = time.Now()
		}
		waited := time.Since(autoState.waitingSince)
		autoMu.Unlock()
		if waited < autoPlaybackMaxWait {
			setAutoResult("update to " + short(target) + " is waiting until nobody is watching")
			return
		}
	}
	res := launchUpdate(repoRoot, statusFile, logFile, false, "", true)
	if ok, _ := res["ok"].(bool); !ok {
		setAutoResult("could not start the update: " + toString(res["error"]))
		return
	}
	autoMu.Lock()
	autoState.LastStarted = time.Now()
	autoState.StartedFor = target
	autoState.waitingSince = time.Time{}
	autoMu.Unlock()
	setAutoResult("updating to " + short(target) + " (" + itoa(behind) + " new commit(s))")
}

func dirty(r gin.H) bool { d, _ := r["dirty"].(bool); return d }

func toString(v interface{}) string {
	s, _ := v.(string)
	return s
}

func toStrings(v interface{}) []string {
	s, _ := v.([]string)
	return s
}

func short(h string) string {
	if len(h) > 7 {
		return h[:7]
	}
	return h
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func readJobStatus(statusFile string) map[string]interface{} {
	data, err := os.ReadFile(statusFile)
	if err != nil {
		return nil
	}
	var st map[string]interface{}
	if json.Unmarshal(data, &st) != nil {
		return nil
	}
	return st
}

func lastJobFailed(statusFile string) bool {
	st := readJobStatus(statusFile)
	return st != nil && (st["state"] == "error" || st["phase"] == "failed")
}

func lastJobTarget(statusFile string) string {
	st := readJobStatus(statusFile)
	if st == nil {
		return ""
	}
	return toString(st["target"])
}

// GetAutoUpdate reports the automatic update settings and what the last
// check found.
func GetAutoUpdate() gin.HandlerFunc {
	return func(c *gin.Context) {
		st := LoadAutoUpdateSettings()
		autoMu.Lock()
		state := autoState
		autoMu.Unlock()
		c.JSON(http.StatusOK, gin.H{
			"ok":               true,
			"enabled":          st.Enabled && !envAutoUpdateOff(),
			"setting":          st.Enabled,
			"env_off":          envAutoUpdateOff(),
			"interval_minutes": st.IntervalMinutes,
			"state":            state,
		})
	}
}

// PutAutoUpdate saves the settings; {"check_now": true} runs a check now.
func PutAutoUpdate() gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Enabled         *bool `json:"enabled"`
			IntervalMinutes *int  `json:"interval_minutes"`
			CheckNow        bool  `json:"check_now"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"ok": false, "error": "invalid request"})
			return
		}
		st := LoadAutoUpdateSettings()
		if req.Enabled != nil {
			st.Enabled = *req.Enabled
		}
		if req.IntervalMinutes != nil {
			st.IntervalMinutes = int(clampInterval(time.Duration(*req.IntervalMinutes)*time.Minute) / time.Minute)
		}
		path, err := autoSettingsFile()
		if err != nil {
			c.JSON(http.StatusOK, gin.H{"ok": false, "error": err.Error()})
			return
		}
		data, _ := json.MarshalIndent(st, "", "  ")
		if err := os.WriteFile(path, data, 0644); err != nil {
			c.JSON(http.StatusOK, gin.H{"ok": false, "error": "cannot save settings: " + err.Error()})
			return
		}
		log.Printf("🔄 Auto-update settings: enabled=%v every %d min", st.Enabled, st.IntervalMinutes)
		if req.CheckNow || req.Enabled != nil && st.Enabled {
			select {
			case autoWake <- struct{}{}:
			default:
			}
		}
		GetAutoUpdate()(c)
	}
}
