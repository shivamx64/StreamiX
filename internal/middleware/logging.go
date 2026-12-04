package middleware

import (
	"log/slog"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const playbackPathPrefix = "/api/v1/playback/"

// redactPlaybackToken removes the signed playback token from a request
// path before it is written to logs. Media URLs are bearer credentials
// for the lifetime of the token.
func redactPlaybackToken(requestPath string) string {
	if !strings.HasPrefix(requestPath, playbackPathPrefix) {
		return requestPath
	}

	remainder := strings.TrimPrefix(requestPath, playbackPathPrefix)
	if remainder == "" {
		return playbackPathPrefix + "[redacted]"
	}

	if separator := strings.IndexByte(remainder, '/'); separator >= 0 {
		return playbackPathPrefix + "[redacted]" + remainder[separator:]
	}

	return playbackPathPrefix + "[redacted]"
}

// Logger logs every HTTP request using slog.
func Logger(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {

		start := time.Now()

		c.Next()

		requestID := c.GetString(RequestIDKey)

		logger.Info(
			"request completed",
			slog.String("request_id", requestID),
			slog.String("method", c.Request.Method),
			slog.String("path", redactPlaybackToken(c.Request.URL.Path)),
			slog.Int("status", c.Writer.Status()),
			slog.Duration("latency", time.Since(start)),
			slog.String("client_ip", c.ClientIP()),
			slog.String("user_agent", c.Request.UserAgent()),
		)
	}
}
