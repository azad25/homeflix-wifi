package handlers

import (
	"homeflix-backend/internal/external"
	"net/http"
	"sort"
	"strconv"

	"homeflix-backend/internal/services"

	"github.com/gin-gonic/gin"
)

// NotificationHandlers contains handlers for notification endpoints
type NotificationHandlers struct {
	notificationService *services.NotificationService
}

// NewNotificationHandlers creates a new notification handlers instance
func NewNotificationHandlers(notificationService *services.NotificationService) *NotificationHandlers {
	return &NotificationHandlers{
		notificationService: notificationService,
	}
}

// GetNotifications retrieves the latest notifications
func (h *NotificationHandlers) GetNotifications(c *gin.Context) {
	// Get limit from query parameter (default 50)
	limitStr := c.DefaultQuery("limit", "50")
	limit, err := strconv.Atoi(limitStr)
	if err != nil || limit <= 0 {
		limit = 50
	}

	notifications := []services.Notification{}
	if h.notificationService != nil {
		var err error
		notifications, err = h.notificationService.GetNotifications(limit)
		if err != nil {
			c.JSON(500, gin.H{"error": "Failed to fetch notifications"})
			return
		}
	}
	var arrivals []external.Arrival
	if value, ok := c.Get("ispArrivals"); ok {
		arrivals, _ = value.([]external.Arrival)
	}
	for _, a := range arrivals {
		n := services.Notification{ID: a.ID, Title: a.Title, Timestamp: a.Added, PosterURL: a.Poster, BackdropURL: a.Banner, LogoURL: a.Logo, TrailerKey: a.Trailer, Overview: a.Overview, Category: "new"}
		if a.Series != 0 {
			n.Type = "new_episodes"
			n.SeriesID = a.Series
			n.SeriesName = a.Title
			n.EpisodeIDs = []uint{a.Episode}
			n.Message = "New episodes available"
		} else {
			n.Type = "new_movies"
			n.MovieIDs = []uint{a.Movie}
			n.Message = "New to stream"
		}
		notifications = append(notifications, n)
	}
	if h.notificationService != nil {
		notifications = fixNotificationArt(h.notificationService.DB(), notifications)
	}
	notifications = keepArrivals(notifications, len(arrivals), limit)
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{
		"notifications": notifications,
		"count":         len(notifications),
	})
}

// keepArrivals sorts the feed newest first and cuts it to limit, keeping room
// for the new ISP titles (the last arrivals entries of list). The server adds
// a generated notification every few seconds, so a title added hours ago was
// always cut off the end of the feed and never shown.
func keepArrivals(list []services.Notification, arrivals, limit int) []services.Notification {
	if arrivals > len(list) {
		arrivals = len(list)
	}
	if arrivals > limit {
		arrivals = limit
	}
	head, isp := list[:len(list)-arrivals], list[len(list)-arrivals:]
	if arrivals == 0 {
		return list // already newest first from Redis, cut to limit
	}
	sort.SliceStable(head, func(i, j int) bool { return head[i].Timestamp > head[j].Timestamp })
	if room := limit - arrivals; len(head) > room {
		head = head[:room]
	}
	out := append(append([]services.Notification{}, head...), isp...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Timestamp > out[j].Timestamp })
	return out
}

// GetNotificationCount returns the total count of notifications
func (h *NotificationHandlers) GetNotificationCount(c *gin.Context) {
	value, _ := c.Get("ispArrivals")
	arrivals, _ := value.([]external.Arrival)
	c.Header("Cache-Control", "private, no-store")
	if h.notificationService == nil {
		c.JSON(http.StatusOK, gin.H{"count": len(arrivals)})
		return
	}
	count, err := h.notificationService.GetNotificationCount()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to get notification count",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"count": count + int64(len(arrivals)),
	})
}

// MarkNotificationAsRead marks a notification as read
func (h *NotificationHandlers) MarkNotificationAsRead(c *gin.Context) {
	notificationID := c.Param("id")

	if h.notificationService == nil {
		c.JSON(200, gin.H{"success": true})
		return
	}
	if err := h.notificationService.MarkAsRead(notificationID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to mark notification as read",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Notification marked as read",
	})
}

// Standalone handler functions for backward compatibility

// GetNotifications returns a handler function for getting notifications
func GetNotifications(notificationService *services.NotificationService) gin.HandlerFunc {
	h := NewNotificationHandlers(notificationService)
	return h.GetNotifications
}

// GetNotificationCount returns a handler function for getting notification count
func GetNotificationCount(notificationService *services.NotificationService) gin.HandlerFunc {
	h := NewNotificationHandlers(notificationService)
	return h.GetNotificationCount
}

// MarkNotificationAsRead returns a handler function for marking notification as read
func MarkNotificationAsRead(notificationService *services.NotificationService) gin.HandlerFunc {
	h := NewNotificationHandlers(notificationService)
	return h.MarkNotificationAsRead
}
