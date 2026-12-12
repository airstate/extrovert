// Package http builds the gin engine: middleware, routes and the JSON error shape.
package http

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	nethttp "net/http"
	"time"

	"core/db/gen/extrovert/table"
	"core/services"

	"github.com/gin-gonic/gin"
	. "github.com/go-jet/jet/v2/sqlite"
	"github.com/rs/zerolog/log"
)

const requestIDHeader = "X-Request-Id"

// Build returns the engine serving every route.
func Build(app *services.Services) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	engine := gin.New()
	engine.Use(gin.Recovery(), requestID(), accessLog())

	engine.GET("/", hello(app))
	engine.GET("/health", health(app))
	if app.Config.Spikes {
		engine.GET("/spike/sse", spikeSSE)
	}

	// One error shape everywhere: unknown routes answer in the same envelope.
	engine.NoRoute(func(c *gin.Context) {
		c.JSON(nethttp.StatusNotFound, gin.H{"ok": false, "error": gin.H{"code": "not_found"}})
	})
	return engine
}

// hello records a visit and greets with the running count.
func hello(app *services.Services) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()

		insert := table.Visits.INSERT(table.Visits.VisitedAt).VALUES(CURRENT_TIMESTAMP())
		if _, err := insert.ExecContext(ctx, app.DB); err != nil {
			internalError(c, err)
			return
		}

		var total struct{ Count int64 }
		count := SELECT(COUNT(STAR).AS("count")).FROM(table.Visits)
		if err := count.QueryContext(ctx, app.DB, &total); err != nil {
			internalError(c, err)
			return
		}

		c.String(nethttp.StatusOK, "hello world (visit #%d)\n", total.Count)
	}
}

func health(app *services.Services) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := app.Probe(c.Request.Context()); err != nil {
			log.Error().Err(err).Msg("health probe failed")
			c.JSON(nethttp.StatusServiceUnavailable, gin.H{"ok": false})
			return
		}
		c.JSON(nethttp.StatusOK, gin.H{"ok": true})
	}
}

// internalError logs the cause and answers with a stable code, never the error text.
func internalError(c *gin.Context, err error) {
	_ = c.Error(err)
	c.JSON(nethttp.StatusInternalServerError, gin.H{"ok": false, "error": gin.H{"code": "internal"}})
}

// requestID keeps an incoming X-Request-Id or mints one, and echoes it back.
func requestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader(requestIDHeader)
		if id == "" {
			buf := make([]byte, 8)
			_, _ = rand.Read(buf)
			id = hex.EncodeToString(buf)
		}
		c.Set(requestIDHeader, id)
		c.Header(requestIDHeader, id)
		c.Next()
	}
}

// accessLog logs each request at a level that follows its status, so a 5xx is an
// error line without a second logger.
func accessLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		status := c.Writer.Status()
		event := log.Info()
		switch {
		case status >= 500:
			event = log.Error()
		case status >= 400:
			event = log.Warn()
		}
		if len(c.Errors) > 0 {
			event = event.Err(fmt.Errorf("%s", c.Errors.String()))
		}
		event.
			Str("method", c.Request.Method).
			Str("path", c.Request.URL.Path).
			Int("status", status).
			Int64("duration_ms", time.Since(start).Milliseconds()).
			Str("request_id", c.GetString(requestIDHeader)).
			Msg("request")
	}
}
