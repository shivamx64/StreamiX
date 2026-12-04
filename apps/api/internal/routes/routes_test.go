package routes

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/shivamx64/streamix/apps/api/internal/container"
	"github.com/shivamx64/streamix/internal/auth"
	"github.com/shivamx64/streamix/internal/config"
	"github.com/shivamx64/streamix/internal/users"
	"github.com/shivamx64/streamix/internal/videos"
)

func TestRegisterMediaRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()

	Register(router, &container.Container{
		Config:          &config.Config{},
		Logger:          slog.Default(),
		UserHandler:     users.NewHandler(nil),
		VideoHandler:    videos.NewHandler(nil),
		PlaybackHandler: videos.NewPlaybackHandler(nil, auth.NewTokenManager(config.AuthConfig{})),
	})

	registered := make(map[string]bool)

	for _, route := range router.Routes() {
		registered[route.Method+" "+route.Path] = true
	}

	want := []string{
		"GET /api/v1/videos/:id/thumbnail",
		"GET /api/v1/videos/:id/hls/*path",
		"GET /api/v1/videos/:id/playback",
		"GET /api/v1/playback/:token/hls/*path",
		"GET /api/v1/playback/:token/thumbnail",
	}

	for _, route := range want {
		if !registered[route] {
			t.Errorf("route %q is not registered", route)
		}
	}
}

func TestMediaRoutesRequireAuthentication(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()

	Register(router, &container.Container{
		Config:          &config.Config{},
		Logger:          slog.Default(),
		UserHandler:     users.NewHandler(nil),
		VideoHandler:    videos.NewHandler(nil),
		PlaybackHandler: videos.NewPlaybackHandler(nil, auth.NewTokenManager(config.AuthConfig{})),
	})

	paths := []string{
		"/api/v1/videos/video-id/hls/master.m3u8",
		"/api/v1/videos/video-id/thumbnail",
	}

	for _, path := range paths {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		response := httptest.NewRecorder()

		router.ServeHTTP(response, request)

		if response.Code != http.StatusUnauthorized {
			t.Errorf("%s status = %d, want %d", path, response.Code, http.StatusUnauthorized)
		}
	}
}
