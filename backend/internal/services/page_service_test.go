package services

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"homeflix-backend/internal/models"
)

func newPageService(t *testing.T) *PageService {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	s := NewPageService(db)
	if err := s.Migrate(); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestEnsureHomePageListsHomeOnce(t *testing.T) {
	s := newPageService(t)
	for i := 0; i < 2; i++ {
		if err := s.EnsureHomePage(); err != nil {
			t.Fatal(err)
		}
	}
	pages, err := s.GetAllPages()
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 || pages[0].Slug != "home" || !pages[0].IsDefault || pages[0].IsNavVisible || pages[0].IsHomePage {
		t.Fatalf("want one hidden built-in home page, got %+v", pages)
	}
	nav, _ := s.GetNavPages()
	if len(nav) != 0 {
		t.Fatalf("home must stay out of the dynamic nav, got %+v", nav)
	}
}

func TestEnsureHomePageAdoptsExistingHomeSlug(t *testing.T) {
	s := newPageService(t)
	if err := s.Create(&models.Page{Slug: "home", Title: "My Home", IsNavVisible: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.EnsureHomePage(); err != nil {
		t.Fatal(err)
	}
	p, err := s.GetBySlug("home")
	if err != nil {
		t.Fatal(err)
	}
	if !p.IsDefault || p.Title != "My Home" {
		t.Fatalf("existing home page should be kept and marked built-in, got %+v", p)
	}
}

func TestBuiltInHomePageCantBeDeletedOrRerouted(t *testing.T) {
	s := newPageService(t)
	if err := s.EnsureHomePage(); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("home"); !errors.Is(err, ErrBuiltInPage) {
		t.Fatalf("delete: want ErrBuiltInPage, got %v", err)
	}
	p, err := s.Update("home", map[string]interface{}{"is_home_page": true, "is_nav_visible": true, "slug": "x", "description": "d"})
	if err != nil {
		t.Fatal(err)
	}
	p, _ = s.GetBySlug("home")
	if p == nil || p.IsHomePage || p.IsNavVisible || p.Description != "d" {
		t.Fatalf("only the description should change, got %+v", p)
	}
}
