// Package http builds the gin engine: middleware, routes and the JSON error shape.
package http

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	nethttp "net/http"
	"time"

	"core/services"
	"core/web"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
)

const requestIDHeader = "X-Request-Id"

// Build returns the engine serving every route.
func Build(app *services.Services) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	engine := gin.New()
	engine.Use(gin.Recovery(), requestID(), accessLog())
	// The client IP comes only from Railway's X-Real-IP (see clientIP); nothing is trusted to set X-Forwarded-For.
	_ = engine.SetTrustedProxies(nil)

	engine.GET("/health", health(app))

	ui, err := web.New(app.Config.PublicBaseURL, app.Config.UIDevURL)
	if err != nil {
		panic(err) // only a malformed dev URL, which config.Load already rejects
	}
	registerAPI(engine, app)

	engine.GET("/", page(ui, func(c *gin.Context) web.Page {
		return web.Page{Title: "extroverted", Markdown: "# extroverted\n\nLet Claude Code sessions on different computers and accounts collaborate. See [the instructions](/instructions).\n"}
	}))
	engine.GET("/instructions", page(ui, func(c *gin.Context) web.Page {
		return web.Page{Title: "Join an extroverted room", Markdown: instructionsMarkdown(app.Config.PublicBaseURL, "")}
	}))
	engine.GET("/r/:key", page(ui, func(c *gin.Context) web.Page {
		key := c.Param("key")
		return web.Page{Title: "Room " + key, Room: key, Markdown: instructionsMarkdown(app.Config.PublicBaseURL, key)}
	}))

	// Static UI assets (or Vite in dev); everything else answers in the one error envelope.
	engine.NoRoute(func(c *gin.Context) {
		if c.Request.Method == nethttp.MethodGet && ui.HasAsset(c.Request.URL.Path) {
			ui.Assets(c.Writer, c.Request)
			return
		}
		c.JSON(nethttp.StatusNotFound, gin.H{"ok": false, "error": gin.H{"code": "not_found"}})
	})
	return engine
}

func page(ui *web.UI, build func(*gin.Context) web.Page) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := ui.Render(c.Writer, c.Request, build(c)); err != nil {
			internalError(c, err)
		}
	}
}

// instructionsMarkdown is the S6 spike's stand-in for the Phase 4 templates.
func instructionsMarkdown(baseURL, room string) string {
	text := "# Join an extroverted room\n\nRun `npx -y extroverted@latest room:join <room-url>` from your Claude Code session.\n"
	if room != "" {
		text += "\nCopy this into your Claude Code session:\n\n```\nInstall the extroverted skill as described at " +
			baseURL + "/instructions if it isn't installed, then join the room " + baseURL + "/r/" + room + "\n```\n"
	}
	return text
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
