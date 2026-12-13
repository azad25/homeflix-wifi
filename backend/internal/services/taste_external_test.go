package services

import (
	"fmt"
	"homeflix-backend/internal/external"
	"testing"
	"time"
)

func TestTasteCombinedIsolation(t *testing.T) {
	db := newTasteTestDB(t)
	movie(db, t, "Home", 2025, "Director", []string{"Actor"}, []string{"Drama"}, "", 8)
	s := NewTasteService(db)
	extras := []external.Suggestion{{ID: 1600000002, Type: "movie", Title: "Home", Year: 2025, Href: "/isp/1/1"}}
	for i := 0; i < 15; i++ {
		v := external.Suggestion{ID: uint(1600000004 + 2*i), Type: "movie", Title: fmt.Sprintf("Film %d", i), Year: 2024, Genres: []string{"Drama"}, Actors: []string{"Actor"}, Directors: []string{"Director"}, Language: "en", Rating: 7, Href: fmt.Sprintf("/isp/1/%d", i+2)}
		if i == 0 {
			v.Played = time.Now().UnixMilli()
			v.Duration = 300
			v.Position = 258
		}
		extras = append(extras, v)
	}
	result, err := s.RecommendWith("1", RecommendOptions{PerRow: 4, External: extras})
	if err != nil || !result.Personalized || rowByKind(result, "because") == nil {
		t.Fatalf("missing personalized rows: %v %+v", err, result)
	}
	found := false
	for _, row := range result.Rows {
		for _, it := range row.Items {
			if it.Title == "Film 0" || it.Title == "Home" && !it.IsLocal {
				t.Fatalf("bad suggestion %+v", it)
			}
			if it.ExternalHref != "" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("no ISP recommendations")
	}
	original, err := s.Recommend("1", 5)
	if err != nil || original.Personalized || len(original.Rows) == 0 {
		t.Fatal("unexpected cached activity")
	}
	for _, row := range original.Rows {
		for _, item := range row.Items {
			if !item.IsLocal {
				t.Fatal("cached external title")
			}
		}
	}
}
