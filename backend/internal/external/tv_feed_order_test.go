package external

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestContinueWatchingIsNewestFirst(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	w := &tvArray{ResponseWriter: c.Writer, limit: 3, byTime: true, extra: []gin.H{
		{"id": uint(901), "last_watched_at": now.Add(-1 * time.Minute)},
		{"id": uint(903), "last_watched_at": now.Add(-3 * time.Hour)},
	}}
	c.Writer = w
	local := `[{"id":1,"last_watched":"` + now.Add(-2*time.Hour).Format(time.RFC3339Nano) + `"},` +
		`{"id":2,"last_watched":"` + now.Add(-5*time.Hour).Format(time.RFC3339Nano) + `"}]`
	c.Data(200, "application/json", []byte(local))

	var rows []struct{ ID uint }
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	var got []uint
	for _, r := range rows {
		got = append(got, r.ID)
	}
	want := []uint{901, 1, 903}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}
