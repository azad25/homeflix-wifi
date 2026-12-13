package external

import (
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Leave a hot rollback journal just as a service interrupted during a batch would.
func TestInterruptedCatalogWrite(t *testing.T) {
	const helper = "HOMEFLIX_TEST_CRASH_CATALOG"
	if os.Getenv(helper) == "child" {
		db, err := sql.Open("sqlite3", "file:"+catalogName+"?mode=rw")
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		if _, err = db.Exec("PRAGMA journal_mode=DELETE; PRAGMA cache_size=3; BEGIN IMMEDIATE; UPDATE external_sources SET name='interrupted'; CREATE TABLE scratch AS SELECT randomblob(262144) AS bytes"); err != nil {
			t.Fatal(err)
		}
		os.Exit(23)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, catalogName)
	db, err := openCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&Source{Name: "preserved", Origin: Origin{Address: dhakaOrigin}}).Error; err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	pool.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestInterruptedCatalogWrite$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), helper+"=child")
	if out, err := cmd.CombinedOutput(); err == nil || cmd.ProcessState.ExitCode() != 23 {
		t.Fatalf("helper: %v %s", err, out)
	}
	if _, err = os.Stat(path + "-journal"); err != nil {
		t.Fatal(err)
	}
	db, err = openCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	pool, _ = db.DB()
	defer pool.Close()
	var name, check string
	if err = pool.QueryRow("SELECT name FROM external_sources").Scan(&name); err != nil || name != "preserved" {
		t.Fatal(name, err)
	}
	if err = pool.QueryRow("PRAGMA integrity_check").Scan(&check); err != nil || check != "ok" {
		t.Fatal(check, err)
	}
}
