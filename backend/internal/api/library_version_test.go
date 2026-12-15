package api

import (
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func libraryTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"CREATE TABLE media (id INTEGER PRIMARY KEY, title TEXT, updated_at DATETIME, deleted_at DATETIME)",
		"CREATE TABLE series (id INTEGER PRIMARY KEY, title TEXT, updated_at DATETIME, deleted_at DATETIME)",
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db
}

// fresh skips the short cache so each Get reads the tables.
func fresh(l *libraryVersion) string {
	l.mu.Lock()
	l.at = time.Time{}
	l.mu.Unlock()
	return l.Get()
}

func TestLibraryVersionFollowsChanges(t *testing.T) {
	db := libraryTestDB(t)
	extra := "isp-1"
	l := newLibraryVersion(db, func() string { return extra })

	empty := fresh(l)
	if empty == "" {
		t.Fatal("an empty library still has a version")
	}
	if again := fresh(l); again != empty {
		t.Fatalf("unchanged library changed version: %s → %s", empty, again)
	}

	db.Exec("INSERT INTO media (id, title, updated_at) VALUES (1, 'A', ?)", time.Unix(1000, 0))
	added := fresh(l)
	if added == empty {
		t.Fatal("adding a title kept the version")
	}

	db.Exec("UPDATE media SET updated_at = ? WHERE id = 1", time.Unix(2000, 0))
	updated := fresh(l)
	if updated == added {
		t.Fatal("new artwork/details kept the version")
	}

	db.Exec("UPDATE media SET deleted_at = ? WHERE id = 1", time.Unix(3000, 0))
	if removed := fresh(l); removed == updated {
		t.Fatal("removing a title kept the version")
	}

	db.Exec("INSERT INTO series (id, title, updated_at) VALUES (1, 'S', ?)", time.Unix(4000, 0))
	withShow := fresh(l)

	extra = "isp-2"
	if fresh(l) == withShow {
		t.Fatal("a change in the extra catalog kept the version")
	}
}

func TestLibraryVersionIsCached(t *testing.T) {
	db := libraryTestDB(t)
	l := newLibraryVersion(db, nil)
	first := l.Get()
	db.Exec("INSERT INTO media (id, title, updated_at) VALUES (1, 'A', ?)", time.Now())
	if l.Get() != first {
		t.Fatal("expected the cached answer inside the TTL")
	}
	if fresh(l) == first {
		t.Fatal("expected a new answer after the TTL")
	}
}

func TestLibraryPushWaitsForQuietThenSendsOnce(t *testing.T) {
	var p libraryPush
	now := time.Unix(0, 0)
	step := func(v string) bool { now = now.Add(libraryWatchEvery); return p.next(v, now) }

	if step("a") {
		t.Fatal("first look must not push")
	}
	if step("a") {
		t.Fatal("no change must not push")
	}
	if step("b") {
		t.Fatal("a change pushes only after a quiet check")
	}
	if !step("b") {
		t.Fatal("a settled change must push")
	}
	if step("b") {
		t.Fatal("must push once per change")
	}
	if step("") {
		t.Fatal("an unreadable library must not push")
	}
}

func TestLibraryPushDuringLongScan(t *testing.T) {
	var p libraryPush
	now := time.Unix(0, 0)
	p.next("v0", now)
	pushed := 0
	for i := 1; i <= 20; i++ { // changes on every check for 10 minutes
		now = now.Add(libraryWatchEvery)
		if p.next(string(rune('a'+i)), now) {
			pushed++
		}
	}
	if pushed == 0 || pushed > 4 {
		t.Fatalf("a long scan should push a few times (at most every %v), got %d", libraryMaxHold, pushed)
	}
}
