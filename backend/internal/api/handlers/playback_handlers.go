package handlers

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"homeflix-backend/internal/services"
)

// Playback and Analytics Handlers

// playbackUser is whose progress a request reads or writes. HomeFlix has one
// household profile, "1", which the web app and the TV app send; a client
// that leaves the header out (the TV's resume lookup does) gets the same
// profile, so every device shares one Continue Watching list and one place
// in each title.
func playbackUser(c *gin.Context) string {
	if id := strings.TrimSpace(c.GetHeader("X-User-ID")); id != "" && id != "anonymous" {
		return id
	}
	return "1"
}

func TrackView(mediaService *services.MediaService, playbackService *services.PlaybackService) gin.HandlerFunc {
	return func(c *gin.Context) {
		mediaID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid media ID"})
			return
		}

		userID := playbackUser(c)

		// Ensure playback progress exists for this user and media
		if err := playbackService.EnsurePlaybackProgress(userID, uint(mediaID)); err != nil {
			// Log error but don't fail the request
			fmt.Printf("Warning: Failed to ensure playback progress for user %s, media %d: %v\n", userID, mediaID, err)
		}

		// Add to recently watched
		if err := playbackService.AddToRecentlyWatched(userID, uint(mediaID)); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to track view"})
			return
		}

		// Increment view count
		media, err := mediaService.GetMediaByID(uint(mediaID))
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "Media not found"})
			return
		}

		media.ViewCount++
		if err := mediaService.UpdateMedia(media); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update view count"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"message": "View tracked successfully"})
	}
}

func UpdatePlaybackProgress(playbackService *services.PlaybackService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			MediaID  uint    `json:"media_id" binding:"required"`
			Position float64 `json:"position" binding:"required"`
			Duration float64 `json:"duration" binding:"required"`
		}

		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		userID := playbackUser(c)

		if err := playbackService.UpdatePlaybackProgress(userID, req.MediaID, req.Position, req.Duration); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update progress"})
			return
		}
		services.Playback.Publish(services.PlaybackEvent{
			MediaID: req.MediaID, Position: req.Position, Duration: req.Duration,
			Completed: req.Duration > 0 && req.Position/req.Duration >= 0.9,
		})

		// Add to recently watched when progress is updated
		if err := playbackService.AddToRecentlyWatched(userID, req.MediaID); err != nil {
			// Log error but don't fail the request since progress was already saved
			fmt.Printf("Warning: Failed to add to recently watched for user %s, media %d: %v\n", userID, req.MediaID, err)
		}

		c.JSON(http.StatusOK, gin.H{"message": "Progress updated successfully"})
	}
}

func InitializePlaybackProgress(playbackService *services.PlaybackService) gin.HandlerFunc {
	return func(c *gin.Context) {
		mediaID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid media ID"})
			return
		}

		userID := playbackUser(c)

		if err := playbackService.EnsurePlaybackProgress(userID, uint(mediaID)); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to initialize progress"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"message": "Progress initialized successfully"})
	}
}

func GetPlaybackProgress(playbackService *services.PlaybackService) gin.HandlerFunc {
	return func(c *gin.Context) {
		mediaID, err := strconv.Atoi(c.Param("id"))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid media ID"})
			return
		}

		userID := playbackUser(c)

		progress, err := playbackService.GetPlaybackProgress(userID, uint(mediaID))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get progress"})
			return
		}

		// If no progress found, return a default progress object
		if progress == nil {
			defaultProgress := map[string]interface{}{
				"media_id":  mediaID,
				"position":  0,
				"duration":  0,
				"progress":  0,
				"completed": false,
			}
			c.JSON(http.StatusOK, defaultProgress)
			return
		}

		c.JSON(http.StatusOK, progress)
	}
}

func GetRecentlyWatched(playbackService *services.PlaybackService) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := playbackUser(c)

		limit := 20
		if l := c.Query("limit"); l != "" {
			if parsed, err := strconv.Atoi(l); err == nil {
				limit = parsed
			}
		}

		// Get recently watched with progress for continue watching functionality
		progress, err := playbackService.GetRecentlyWatchedWithProgress(userID, limit)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get recently watched"})
			return
		}

		// Transform to match frontend expectations
		type RecentlyWatchedResponse struct {
			ID              uint    `json:"id"`
			MediaID         uint    `json:"media_id"`
			UserID          string  `json:"user_id"`
			LastWatchedAt   string  `json:"last_watched_at"`
			ProgressSeconds int     `json:"progress_seconds"`
			DurationSeconds int     `json:"duration_seconds"`
			Media           interface{} `json:"media"`
		}

		var response []RecentlyWatchedResponse
		for _, p := range progress {
			response = append(response, RecentlyWatchedResponse{
				ID:              p.ID,
				MediaID:         p.MediaID,
				UserID:          p.UserID,
				LastWatchedAt:   p.LastWatched.Format("2006-01-02T15:04:05Z07:00"),
				ProgressSeconds: int(p.Position),
				DurationSeconds: int(p.Duration),
				Media:           p.Media,
			})
		}

		c.JSON(http.StatusOK, response)
	}
}

func GetContinueWatching(playbackService *services.PlaybackService) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := playbackUser(c)

		limit := 10
		if l := c.Query("limit"); l != "" {
			if parsed, err := strconv.Atoi(l); err == nil {
				limit = parsed
			}
		}

		progress, err := playbackService.GetContinueWatching(userID, limit)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get continue watching"})
			return
		}

		c.JSON(http.StatusOK, progress)
	}
}

func GetWatchHistory(playbackService *services.PlaybackService) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := playbackUser(c)

		limit := 50
		if l := c.Query("limit"); l != "" {
			if parsed, err := strconv.Atoi(l); err == nil {
				limit = parsed
			}
		}

		history, err := playbackService.GetWatchHistory(userID, limit)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get watch history"})
			return
		}

		c.JSON(http.StatusOK, history)
	}
}

func GetWatchStats(playbackService *services.PlaybackService) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := playbackUser(c)

		stats, err := playbackService.GetWatchStats(userID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get watch stats"})
			return
		}

		c.JSON(http.StatusOK, stats)
	}
}

// PlaybackEvents: GET /api/playback/events (Server-Sent Events). Sends a
// "progress" event whenever any device saves its place in a title, so open
// pages can refresh Continue Watching right away.
func PlaybackEvents() gin.HandlerFunc {
	return func(c *gin.Context) {
		ch, unsubscribe := services.Playback.Subscribe()
		defer unsubscribe()
		_ = http.NewResponseController(c.Writer).SetWriteDeadline(time.Time{})
		c.Header("Content-Type", "text/event-stream")
		c.Header("Cache-Control", "no-store")
		c.Header("Connection", "keep-alive")
		c.Header("X-Accel-Buffering", "no")
		c.Status(http.StatusOK)
		_, _ = fmt.Fprint(c.Writer, "retry: 3000\n: connected\n\n")
		c.Writer.Flush()
		keepAlive := time.NewTicker(20 * time.Second)
		defer keepAlive.Stop()
		c.Stream(func(w io.Writer) bool {
			select {
			case e := <-ch:
				c.SSEvent("progress", e)
				return true
			case <-keepAlive.C:
				_, _ = fmt.Fprint(w, ": keep-alive\n\n")
				return true
			case <-c.Request.Context().Done():
				return false
			}
		})
	}
}
