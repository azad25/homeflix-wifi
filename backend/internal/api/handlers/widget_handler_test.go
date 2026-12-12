package handlers

import (
	"reflect"
	"testing"
)

// The Settings editor sends the whole widget: snake_case fields as loaded
// plus the camelCase fields its form edited.
func TestWidgetColumnUpdates_EditedValueWins(t *testing.T) {
	in := map[string]interface{}{
		"id":           float64(7),
		"created_at":   "2026-12-11T10:00:00Z",
		"updated_at":   "2026-12-11T10:00:00Z",
		"name":         "Trending",
		"enabled":      false,
		"content_type": "mixed",
		"contentType":  "movies",
		"max_items":    float64(10),
		"maxItems":     float64(20),
		"data_source":  "local",
		"items":        []interface{}{"not a column"},
	}
	// Map order is random: run it a few times.
	for i := 0; i < 20; i++ {
		got := widgetColumnUpdates(in)
		want := map[string]interface{}{
			"name":         "Trending",
			"enabled":      false,
			"content_type": "movies",
			"max_items":    float64(20),
			"data_source":  "local",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestWidgetColumnUpdates_IgnoresNulls(t *testing.T) {
	got := widgetColumnUpdates(map[string]interface{}{"maxItems": nil, "max_items": float64(5)})
	if !reflect.DeepEqual(got, map[string]interface{}{"max_items": float64(5)}) {
		t.Fatalf("got %v", got)
	}
}
