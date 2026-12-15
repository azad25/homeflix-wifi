package external

import "testing"

func TestLibraryVersionFollowsCatalog(t *testing.T) {
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	s := &service{db: db}

	empty := s.libraryVersion()
	if s.libraryVersion() != empty {
		t.Fatal("unchanged catalog changed version")
	}
	src := Source{Name: "ISP", Enabled: true, Visibility: Visibility{Published: true}, Origin: Origin{Address: dhakaOrigin, IP: "172.17.50.240"}}
	db.Create(&src)
	withSource := s.libraryVersion()
	if withSource == empty {
		t.Fatal("a new source kept the version")
	}

	db.Create(&Item{SourceID: src.ID, Entry: Entry{Title: "Film", Year: 2020, Path: "/f.mp4"}})
	withTitle := s.libraryVersion()
	if withTitle == withSource {
		t.Fatal("a new title kept the version")
	}

	db.Create(&Metadata{SourceID: src.ID, Identity: "auto:movie:1", Name: "Film"})
	matched := s.libraryVersion()
	if matched == withTitle {
		t.Fatal("a new match kept the version")
	}
	db.Model(&Metadata{}).Where("identity = ?", "auto:movie:1").Update("poster", "/p.jpg")
	withArt := s.libraryVersion()
	if withArt == matched {
		t.Fatal("new artwork kept the version")
	}

	db.Model(&Source{}).Where("id = ?", src.ID).Update("tv", true)
	if s.libraryVersion() == withArt {
		t.Fatal("showing a source on TVs kept the version")
	}
}
