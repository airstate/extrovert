// Package http builds the gin engine: middleware, routes and the JSON error shape.
package http

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	nethttp "net/http"
	"strings"
	"time"

	"core/buildinfo"
	"core/services"
	"core/templates"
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

	text := templates.For(app.Config.PublicBaseURL, app.Config.DevCLI)
	markdown := func(name string, data templates.Data) gin.HandlerFunc {
		return func(c *gin.Context) {
			out, err := templates.Render(name, data)
			if err != nil {
				internalError(c, err)
				return
			}
			c.Data(nethttp.StatusOK, "text/markdown; charset=utf-8", []byte(out))
		}
	}
	rendered := func(c *gin.Context, title, name string, data templates.Data) {
		out, err := templates.Render(name, data)
		if err != nil {
			internalError(c, err)
			return
		}
		if err := ui.Render(c.Writer, c.Request, web.Page{Title: title, Markdown: out, Room: data.Room, JoinMessage: joinMessageFor(data)}); err != nil {
			internalError(c, err)
		}
	}

	engine.GET("/skill.md", markdown("skill.md.tmpl", text))
	engine.GET("/instructions.md", markdown("instructions.md.tmpl", text))
	engine.GET("/instructions", func(c *gin.Context) { rendered(c, "Join an extroverted room", "instructions.md.tmpl", text) })
	engine.GET("/r/:key", func(c *gin.Context) {
		key, asMarkdown := strings.CutSuffix(c.Param("key"), ".md")
		// The key is rendered into a command agents run: anything but a valid key is a 404.
		data, ok := text.WithValidRoom(key)
		if !ok {
			c.JSON(nethttp.StatusNotFound, gin.H{"ok": false, "error": gin.H{"code": "not_found"}})
			return
		}
		if asMarkdown {
			markdown("room.md.tmpl", data)(c)
			return
		}
		rendered(c, "Join a shared Claude Code room", "room.md.tmpl", data)
	})
	engine.GET("/", page(ui, func(c *gin.Context) web.Page {
		return web.Page{Title: "extroverted", Markdown: "# extroverted\n\nLet Claude Code sessions on different computers and accounts collaborate. See [the instructions](/instructions).\n"}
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

func health(app *services.Services) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := app.Probe(c.Request.Context()); err != nil {
			log.Error().Err(err).Msg("health probe failed")
			c.JSON(nethttp.StatusServiceUnavailable, gin.H{"ok": false})
			return
		}
		c.JSON(nethttp.StatusOK, gin.H{"ok": true, "commit": buildinfo.Commit()})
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

func joinMessageFor(d templates.Data) string {
	if d.Room == "" {
		return ""
	}
	return d.JoinMessage()
}
