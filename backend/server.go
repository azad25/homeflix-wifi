package main

import (
	"context"
	"fmt"
	"homeflix-backend/internal/api/handlers"
	"homeflix-backend/internal/privacy"
	"homeflix-backend/internal/services/discovery"
	"homeflix-backend/internal/services/governor"
	"homeflix-backend/internal/services/libclean"
	"homeflix-backend/internal/services/libgen"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"homeflix-backend/internal/adapters"
	"homeflix-backend/internal/api"
	"homeflix-backend/internal/config"
	"homeflix-backend/internal/database"
	"homeflix-backend/internal/external"
	"homeflix-backend/internal/models"
	"homeflix-backend/internal/music"
	"homeflix-backend/internal/scanner"
	"homeflix-backend/internal/services"
	"homeflix-backend/internal/services/previews"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	"gorm.io/gorm"
)

func main() {
	// Load environment variables
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found")
	}
	// Privacy guard: outbound requests drop referrers and tracking
	// parameters, can use a proxy or DNS-over-HTTPS, and are logged by host.
	// Before any service creates an HTTP client. HOMEFLIX_PRIVACY=off skips it.
	if !privacy.Disabled() {
		privacy.Install()
	}

	// Load configuration
	cfg := config.Load()

	// Initialize database
	db, err := database.Initialize(cfg.DatabaseURL)
	if err != nil {
		log.Fatal("Failed to initialize database:", err)
	}
	// Library generation: caches derived from the library (catalog,
	// recommendations) rebuild only after a library write.
	libgen.Watch(db)

	// Library cleanup: entries that aren't movies or episodes (source code
	// with a .ts extension, samples, extras, clips) are removed shortly after
	// startup and after every scan. Database rows only; files are untouched.
	scanner.Mon.OnRunEnd(func() { libclean.Run(db) })
	go func() {
		time.Sleep(20 * time.Second)
		libclean.Run(db)
	}()

	// Auto-migrate music tables
	if err := db.AutoMigrate(&music.Track{}, &music.Playlist{}, &music.PlaylistTrack{}, &music.UserLike{}, &music.RecentlyPlayed{}, &music.SearchHistory{}); err != nil {
		log.Printf("Failed to migrate music tables: %v", err)
	}

	// Auto-migrate collection tables
	if err := models.MigrateCollectionTables(db); err != nil {
		log.Printf("Failed to migrate collection tables: %v", err)
	}

	// Auto-migrate torrent tables
	if err := models.MigrateTorrentTables(db); err != nil {
		log.Printf("Failed to migrate torrent tables: %v", err)
	}

	// Initialize music service
	youtubeAPIKey := os.Getenv("YOUTUBE_API_KEY")
	if youtubeAPIKey == "" {
		log.Println("⚠️ YOUTUBE_API_KEY not set - music features will be limited")
	}
	musicService := music.NewService(db, youtubeAPIKey)
	musicHandler := music.NewHandler(musicService)

	// Initialize services
	mediaService := services.NewMediaService(db)
	streamService := services.NewOptimizedStreamService(int64(cfg.CacheSize), int64(cfg.ChunkSize))
	thumbnailService := services.NewThumbnailService()
	userService := services.NewUserService(db)
	recommendationService := services.NewRecommendationService(db)
	playbackService := services.NewPlaybackService(db)
	geminiService := services.NewGeminiService()
	celeryService := services.NewCeleryService()
	alacService := services.NewALACAudioService("./alac_audio")
	tmdbService := services.NewTMDBService()
	newsService := services.NewNewsService()

	// Initialize Redis asset cache for instant asset loading
	redisURL := os.Getenv("REDIS_URL")
	if redisURL == "" {
		redisURL = "redis://localhost:6379/0" // Default Redis URL with auth
	}
	redisCache, err := services.NewRedisAssetCache(redisURL)
	if err != nil {
		log.Printf("⚠️ Failed to initialize Redis asset cache: %v", err)
		log.Printf("Asset serving will fall back to enhanced handlers without Redis caching")
		redisCache = nil
	} else {
		log.Printf("✅ Redis asset cache initialized successfully")
	}

	// Integrate ALAC service with streaming service for automatic ALAC audio streaming
	streamService.SetALACService(alacService)

	// Initialize on-the-fly transcoding service for MKV/HEVC files
	hwAccel := os.Getenv("HW_ACCEL")
	if hwAccel == "" {
		hwAccel = "none" // Default to software encoding
	}
	transcodeService := services.NewTranscodeService(hwAccel)
	log.Printf("🎬 Transcode service initialized (HW Accel: %s)", hwAccel)

	// Stream profile service: probe-once codec/container info stored in DB,
	// so play-time decisions never run ffprobe
	streamProfileService := services.NewStreamProfileService(db)

	// HLS service: NVENC/NVDEC-backed seekable streaming for anything a
	// client can't play natively
	hlsService := services.NewHLSService("./hls_cache")

	// Resource governor: background work (previews, thumbnails, scans,
	// trailer encodes) gets CPU/disk by priority, and backs off while
	// someone is watching or the host is short of CPU or memory.
	governor.Default.CountStreams(hlsService.ActiveSessions)
	governor.Default.CountStreams(transcodeService.GetActiveStreams)
	handlers.LoadGovernorSettings()
	governor.Default.Start(context.Background(), 2*time.Second)

	// Indexed library search (FTS5 with LIKE fallback)
	searchService := services.NewSearchService(db)

	// Initialize poster service
	posterService := services.NewPosterService("./posters")

	// Initialize OpenSubtitles service
	openSubService := services.NewOpenSubtitlesService()

	// Integrate ALAC service with thumbnail service for preview clips with ALAC audio
	thumbnailService.SetALACService(alacService)

	// Preview clips: one job per title, hovers first, smart storage + budget
	thumbDir := os.Getenv("THUMBNAIL_PATH")
	if thumbDir == "" {
		thumbDir = "./thumbnails"
	}
	previewEngine := previews.New(db, thumbDir, "./backend/previews")
	previewEngine.Start(context.Background())
	thumbnailService.SetPreviewEngine(previewEngine)

	// Create service adapters to resolve interface compatibility
	mediaServiceAdapter := adapters.NewMediaServiceAdapter(mediaService)
	thumbnailServiceAdapter := adapters.NewThumbnailServiceAdapter(thumbnailService)
	posterServiceAdapter := adapters.NewPosterServiceAdapter(posterService)
	geminiServiceAdapter := adapters.NewGeminiServiceAdapter(geminiService)
	celeryServiceAdapter := adapters.NewCeleryServiceAdapter(celeryService)
	alacServiceAdapter := adapters.NewALACAudioServiceAdapter(alacService)
	tmdbServiceAdapter := adapters.NewTMDBServiceAdapter(tmdbService)
	recommendationServiceAdapter := adapters.NewRecommendationServiceAdapter(recommendationService)

	// Integrate TMDB service with poster service for TMDB poster downloads
	posterServiceAdapter.SetTMDBService(tmdbServiceAdapter)

	// Initialize notification service with Redis
	var notificationService *services.NotificationService
	if redisURL != "" {
		var err error
		notificationService, err = services.NewNotificationService(redisURL, db, tmdbService)
		if err != nil {
			log.Printf("⚠️ Failed to initialize notification service: %v", err)
			log.Printf("Notification system will be disabled")
			notificationService = nil
		} else {
			log.Printf("✅ Notification service initialized successfully")
			// Start background notification generation
			notificationService.Start()

			// Create some initial diverse notifications for better UX
			go func() {
				time.Sleep(2 * time.Second) // Wait for services to be ready
				log.Printf("🔔 Creating initial diverse notifications...")

				// Create different types of notifications
				if err := notificationService.CreateTMDBTrendingMoviesNotification(); err != nil {
					log.Printf("❌ Failed to create trending movies notification: %v", err)
				}

				if err := notificationService.CreateTMDBUpcomingMoviesNotification(); err != nil {
					log.Printf("❌ Failed to create upcoming movies notification: %v", err)
				}

				if err := notificationService.CreateTMDBNowPlayingNotification(); err != nil {
					log.Printf("❌ Failed to create now playing notification: %v", err)
				}

				if err := notificationService.CreateTMDBUpcomingTVNotification(); err != nil {
					log.Printf("❌ Failed to create upcoming TV notification: %v", err)
				}

				if err := notificationService.CreateTMDBNowAiringTVNotification(); err != nil {
					log.Printf("❌ Failed to create now airing TV notification: %v", err)
				}
			}()

			defer notificationService.Close()
		}
	} else {
		log.Printf("⚠️ Redis URL not configured, notification system disabled")
		notificationService = nil
	}

	// Create notification service adapter for scanner
	notificationServiceAdapter := adapters.NewNotificationServiceAdapter(notificationService)

	// Initialize media scanner with adapted services
	mediaScanner := scanner.NewMediaScanner(cfg.MediaPath, mediaServiceAdapter, thumbnailServiceAdapter, posterServiceAdapter, geminiServiceAdapter, celeryServiceAdapter, alacServiceAdapter, tmdbServiceAdapter, recommendationServiceAdapter, notificationServiceAdapter, openSubService)
	// Settings > Scanner: live counters, and the scanner's lines from the
	// server log (the same ones the terminal shows).
	scanner.Mon.SetStatsSource(mediaScanner.GetScanStats)
	log.SetOutput(io.MultiWriter(os.Stderr, scanner.Mon))

	// Wire subtitle matcher with the concrete media service (the adapter type-assertion inside NewMediaScanner always fails)
	if openSubService.IsConfigured() {
		mediaScanner.SetSubtitleMatcherService(services.NewSubtitleMatcherService(openSubService, mediaService))
	}

	// Wire stream profile probing so the scanner fills codec columns for new files
	mediaScanner.SetStreamProfileService(streamProfileService)

	// Load media paths from database and configure scanner
	loadMediaPathsFromDatabase(db, mediaScanner)

	// Initialize watcher service for real-time file monitoring - watch ALL dynamic media paths
	watchPaths := mediaScanner.GetMediaPaths()
	if len(watchPaths) == 0 {
		watchPaths = []string{cfg.MediaPath}
	}
	watcherService, err := services.NewWatcherService(mediaScanner, watchPaths)
	if err != nil {
		log.Printf("Failed to initialize watcher service: %v", err)
	} else {
		log.Println("Watcher service initialized successfully")

		// Start the file watcher
		if err := watcherService.Start(); err != nil {
			log.Printf("Failed to start file watcher: %v", err)
		} else {
			log.Println("File watcher started successfully")
		}
	}

	// Start comprehensive media sync validation on startup
	go func() {
		log.Println("Starting comprehensive media sync validation on server startup...")
		log.Printf("Scanning media path: %s", cfg.MediaPath)

		// CRITICAL: Ensure complete sync validation first
		if err := mediaScanner.EnsureCompleteSyncOnStartup(); err != nil {
			log.Printf("❌ Startup sync validation failed: %v", err)
		}

		// Then perform regular scanning
		if err := mediaScanner.ScanMediaLibrary(); err != nil {
			log.Printf("Media scanning error: %v", err)
		} else {
			log.Println("Initial media scanning completed successfully")
		}
	}()

	// Setup Gin router with performance optimizations
	gin.SetMode(gin.ReleaseMode) // Production mode for better performance
	r := gin.New()

	// Custom recovery middleware with timeout protection
	r.Use(gin.LoggerWithFormatter(func(param gin.LogFormatterParams) string {
		// Minimal logging for performance
		if param.StatusCode >= 400 {
			return fmt.Sprintf("%s - %s %s %d %s\n",
				param.TimeStamp.Format("15:04:05"),
				param.Method, param.Path, param.StatusCode, param.Latency)
		}
		return ""
	}))

	// Custom recovery with broken pipe handling
	r.Use(func(c *gin.Context) {
		defer func() {
			if err := recover(); err != nil {
				if errStr, ok := err.(string); ok && strings.Contains(errStr, "broken pipe") {
					// Don't log broken pipe as error - client disconnection is normal
					return
				}
				log.Printf("Panic recovered: %v", err)
				c.AbortWithStatus(http.StatusInternalServerError)
			}
		}()
		c.Next()
	})

	// Timeout middleware to prevent hanging
	r.Use(func(c *gin.Context) {
		// Media streams get no deadline: a movie is one long response read
		// at playback speed, and a fixed timeout stops it mid-play. Client
		// disconnects still cancel the request context.
		// Long-lived cast connections (TV WebSocket, status SSE) too.
		// TV app update downloads/uploads can be slow on weak Wi-Fi.
		if external.IsVideoRequest(c.Request) || strings.HasPrefix(c.Request.URL.Path, "/api/stream/") || strings.HasPrefix(c.Request.URL.Path, "/api/cast/") ||
			strings.HasPrefix(c.Request.URL.Path, "/api/app/tv/download/") || c.Request.URL.Path == "/api/admin/app/tv/upload" ||
			c.Request.URL.Path == "/api/admin/app/tv/fetch" ||
			strings.HasPrefix(c.Request.URL.Path, "/api/livetv/p/") ||
			c.Request.URL.Path == "/api/buzz/stream" {
			c.Next()
			return
		}

		ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})

	// Playback activity for the governor: direct play, HLS and Live TV.
	r.Use(func(c *gin.Context) {
		p := c.Request.URL.Path
		isStream := external.IsVideoRequest(c.Request) || (strings.HasPrefix(p, "/api/stream/") && !strings.HasSuffix(p, "/info") && c.Request.Method == http.MethodGet) ||
			strings.HasPrefix(p, "/api/livetv/p/")
		if !isStream {
			c.Next()
			return
		}
		key := c.ClientIP() + " " + strings.SplitN(strings.TrimPrefix(strings.TrimPrefix(p, "/api/stream/"), "/api/livetv/p/"), "/", 2)[0]
		done := governor.Default.Track() // in flight
		c.Next()
		done()
		if c.Writer.Status() < 400 {
			governor.Default.Seen(key) // still watching for SeenWindow after this request
		}
	})

	// Compress JSON/text responses (big library and widget payloads)
	r.Use(api.Gzip())

	// CORS middleware with optimizations
	r.Use(external.PlayerCORS(cors.New(cors.Config{
		AllowOrigins:     []string{"*"},
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS", "HEAD"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Accept", "Authorization", "X-User-ID", "x-user-id", "X-Session-ID", "x-session-id", "Range", "Cache-Control", "Pragma", "Expires", "X-Cast-Sender"},
		ExposeHeaders:    []string{"Content-Length", "Content-Range", "Accept-Ranges", "Content-Type", "X-Cache", "Connection"},
		AllowCredentials: false,          // Set to false when using wildcard origin
		MaxAge:           12 * time.Hour, // Cache preflight for 12 hours
	})))

	// Start news service
	newsService.Start()

	// Initialize API routes
	api.SetupRoutes(r, mediaService, streamService, thumbnailService, userService, recommendationService, playbackService, geminiService, celeryService, alacService, tmdbService, mediaScanner, watcherService, redisCache, transcodeService, newsService, posterService, openSubService, notificationService, streamProfileService, hlsService, searchService, db)

	// Setup music API routes
	musicRoutes := r.Group("/api/music")
	{
		musicRoutes.GET("/search", musicHandler.SearchTracks)
		musicRoutes.GET("/trending", musicHandler.GetTrendingTracks)
		musicRoutes.GET("/charts", musicHandler.GetTopCharts)
		musicRoutes.GET("/new-releases", musicHandler.GetNewReleases)
		musicRoutes.GET("/genre/:genre", musicHandler.GetGenreMusic)
		musicRoutes.GET("/mood/:mood", musicHandler.GetMoodMusic)
		musicRoutes.POST("/playlists", musicHandler.CreatePlaylist)
		musicRoutes.GET("/playlists", musicHandler.GetPlaylists)
		musicRoutes.GET("/playlists/:id", musicHandler.GetPlaylist)
		musicRoutes.POST("/playlists/:id/tracks", musicHandler.AddTrackToPlaylist)
		musicRoutes.POST("/tracks/:id/like", musicHandler.LikeTrack)
		musicRoutes.GET("/tracks/liked", musicHandler.GetLikedTracks)
		musicRoutes.POST("/tracks/:id/play", musicHandler.PlayTrack)
		musicRoutes.GET("/tracks/recent", musicHandler.GetRecentlyPlayed)
		musicRoutes.GET("/tracks/:youtube_id/stream", musicHandler.GetTrackStream)
	}

	// Start server with optimizations
	port := os.Getenv("PORT")
	if port == "" {
		port = "8252"
	}

	// Let the TV app find this server on the home network (UDP 8253).
	// Turn off with HOMEFLIX_DISCOVERY=off.
	if httpPort, err := strconv.Atoi(port); err == nil {
		if cfg, ok := discovery.ConfigFromEnv(httpPort); ok {
			discovery.Start(context.Background(), cfg)
		}
	}

	// Create HTTP server with optimized settings
	srv := &http.Server{
		Addr:           "0.0.0.0:" + port,
		Handler:        r,
		ReadTimeout:    30 * time.Second,  // Prevent slow clients from hanging server
		WriteTimeout:   5 * time.Minute,   // Stream handlers lift this per response (prepareLongStream)
		IdleTimeout:    120 * time.Second, // Keep connections alive for better performance
		MaxHeaderBytes: 1 << 20,           // 1MB max header size
	}

	log.Printf("🚀 HomeFlix Server starting on port %s", port)
	log.Printf("🌐 Server accessible at http://0.0.0.0:%s", port)
	log.Printf("⚡ Performance optimizations: Sendfile=%v, DirectIO=%v, TCP_NODELAY=true", true, true)
	log.Printf("📊 Resource limits: ReadTimeout=30s, WriteTimeout=5m, IdleTimeout=2m")

	log.Fatal(srv.ListenAndServe())
}

// loadMediaPathsFromDatabase loads media paths from database and configures the scanner
func loadMediaPathsFromDatabase(db *gorm.DB, mediaScanner *scanner.MediaScanner) {
	var mediaPaths []models.MediaPath
	if err := db.Where("is_active = ?", true).Order("priority DESC, created_at ASC").Find(&mediaPaths).Error; err != nil {
		log.Printf("⚠️ Failed to load media paths from database: %v", err)
		return
	}

	if len(mediaPaths) == 0 {
		log.Printf("⚠️ No active media paths found in database")
		return
	}

	var paths []string
	for _, mp := range mediaPaths {
		paths = append(paths, mp.Path)
		log.Printf("📁 Loaded media path: %s (%s) - %s", mp.Path, mp.PathType, mp.Name)
	}

	mediaScanner.SetMediaPaths(paths)
	log.Printf("✅ Media scanner configured with %d paths", len(paths))
}
