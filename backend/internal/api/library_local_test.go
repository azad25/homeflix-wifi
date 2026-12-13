package api

import (
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"homeflix-backend/internal/external"
)

func TestLibraryLocalLookup(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	for _, stmt := range []string{
		"CREATE TABLE media(id,deleted_at,type,tmdb_id,year,title,series_id,season_number,season,episode_number,episode)",
		"CREATE TABLE series(id,deleted_at,tmdb_id,year,title)",
		"INSERT INTO series VALUES (1,NULL,42,2001,'A')",
		"INSERT INTO media(id,type,tmdb_id,year,title,deleted_at) VALUES (1,'movie',0,2001,'A',NULL),(2,'movie',5,2001,'A',NULL),(3,'movie',0,2002,'A',NULL),(4,'movie',42,2001,'A',1)",
		"INSERT INTO media(id,type,series_id,season,episode) VALUES(5,'episode',1,1,2)",
		"PRAGMA query_only=ON",
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	find := libraryLocalLookup(db)
	e := external.Entry{TMDB: 42, Title: " a ", Year: 2001}
	if m := find(e); len(m) != 1 || m[0].ID != 1 {
		t.Fatalf("wrong movie %v", m)
	}
	tv := tvLocalCatalog(db)
	if used, err := tv.Occupied(); err != nil || used {
		t.Fatalf("unexpected collision: %v", err)
	}
	if matches := tv.Movies([]external.Item{{ID: 9, Entry: e}}); matches[9] != 1 {
		t.Fatalf("wrong TV match %v", matches)
	}
	n := 1
	e.Season = &n
	if m := find(e); len(m) != 1 || m[0].ID != 5 || m[0].Season != 1 || m[0].Episode != 2 {
		t.Fatalf("wrong episode %v", m)
	}
	if len(find(external.Entry{Title: "A"})) != 0 {
		t.Error("matched by title alone")
	}
}
