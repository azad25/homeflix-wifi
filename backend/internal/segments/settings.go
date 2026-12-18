// Package segments finds where an episode's intro, recap and end credits are,
// for the players' Skip Intro button and Next Episode countdown
// (docs/SKIP_INTRO.md).
//
// Times come from two community databases: TheIntroDB (api.theintrodb.org,
// an optional API key raises its limits) and IntroDB (api.introdb.app, no
// key). Answers are kept in the media_segments table so each episode is
// looked up once. Only titles, ids and episode numbers are sent; nothing about
// the people watching.
//
// The TheIntroDB key is pasted in Settings > Playback and kept in
// .intro-segments.json next to the repository (gitignored, owner-only file).
// It is never logged, never returned by the API and never sent to the apps.
package segments

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
)

// Settings are the server-side choices for intro and credits times.
type Settings struct {
	// Enabled turns the lookups on (default). Off: the players get no times
	// and behave as they did before.
	Enabled bool `json:"enabled"`
	// APIKey is the user's own TheIntroDB key. Empty: TheIntroDB is asked
	// without a key (lower limits), then IntroDB.
	APIKey string `json:"theintrodb_api_key,omitempty"`
}

// View is what Settings shows: never the key itself.
type View struct {
	Enabled bool   `json:"enabled"`
	KeySet  bool   `json:"key_set"`
	KeyHint string `json:"key_hint,omitempty"` // last 4 characters, to tell keys apart
	EnvOff  bool   `json:"env_off"`
	// KeyNote is set when TheIntroDB refused the saved key.
	KeyNote string `json:"key_note,omitempty"`
}

var (
	current  atomic.Pointer[Settings]
	saveMu   sync.Mutex
	filePath string
	pathMu   sync.Mutex
)

// Disabled reports HOMEFLIX_SKIP_INTRO=off.
func Disabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("HOMEFLIX_SKIP_INTRO"))) {
	case "off", "0", "false", "no", "disabled":
		return true
	}
	return false
}

// Current returns the settings in force.
func Current() Settings {
	if s := current.Load(); s != nil {
		return *s
	}
	s := load()
	current.Store(&s)
	return s
}

// Public is the masked view for Settings.
func Public() View {
	s := Current()
	v := View{Enabled: s.Enabled, KeySet: s.APIKey != "", EnvOff: Disabled()}
	if v.KeySet {
		v.KeyNote = KeyProblem()
	}
	if n := len(s.APIKey); n >= 12 {
		v.KeyHint = s.APIKey[n-4:]
	}
	return v
}

func settingsFile() string {
	if p := strings.TrimSpace(os.Getenv("HOMEFLIX_SKIP_INTRO_FILE")); p != "" {
		return p
	}
	pathMu.Lock()
	defer pathMu.Unlock()
	if filePath != "" {
		return filePath
	}
	dir, err := os.Getwd()
	if err != nil {
		return ".intro-segments.json"
	}
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			filePath = filepath.Join(d, ".intro-segments.json")
			return filePath
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	filePath = filepath.Join(dir, ".intro-segments.json")
	return filePath
}

func load() Settings {
	s := Settings{Enabled: true}
	if data, err := os.ReadFile(settingsFile()); err == nil {
		_ = json.Unmarshal(data, &s)
	}
	s.APIKey = cleanKey(s.APIKey)
	return s
}

func cleanKey(k string) string {
	k = strings.TrimSpace(k)
	k = strings.TrimPrefix(k, "Bearer ")
	return strings.TrimSpace(k)
}

// ValidateKey accepts an empty key (remove) or a plausible API key: printable,
// no spaces, 8 to 256 characters.
func ValidateKey(k string) error {
	if k == "" {
		return nil
	}
	if len(k) < 8 || len(k) > 256 {
		return errors.New("that doesn't look like a TheIntroDB API key")
	}
	for _, r := range k {
		if r <= ' ' || r > '~' {
			return errors.New("that doesn't look like a TheIntroDB API key")
		}
	}
	return nil
}

// Save stores new settings (owner-only file) and applies them at once.
func Save(s Settings) error {
	s.APIKey = cleanKey(s.APIKey)
	if err := ValidateKey(s.APIKey); err != nil {
		return err
	}
	saveMu.Lock()
	defer saveMu.Unlock()
	data, _ := json.MarshalIndent(s, "", "  ")
	path := settingsFile()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Chmod(path, 0o600)
	old := Current()
	current.Store(&s)
	if old.APIKey != s.APIKey {
		keyProblem.Delete("theintrodb")
		forgetMisses() // a new key may find what the old lookups didn't
	}
	return nil
}
