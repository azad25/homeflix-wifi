package handlers

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestPlaybackUserIsSharedByEveryDevice(t *testing.T) {
	for header, want := range map[string]string{"": "1", "anonymous": "1", "1": "1", "2": "2"} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("GET", "/api/playback/progress/5", nil)
		if header != "" {
			c.Request.Header.Set("X-User-ID", header)
		}
		if got := playbackUser(c); got != want {
			t.Errorf("X-User-ID %q: got %q, want %q", header, got, want)
		}
	}
}
