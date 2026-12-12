// Package http builds the gin engine: middleware, routes and the JSON error shape.
package http

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	nethttp "net/http"
	"regexp"
	"strings"
	"time"

	"core/buildinfo"
	"core/rooms"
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

	text := templates.For(app.Config.PublicBaseURL, app.Config.DevCLI).WithAgentNote(app.Config.AgentNote)
	// Markdown is for agents, so it carries only their instructions.
	markdown := func(name string, data templates.Data) gin.HandlerFunc {
		return func(c *gin.Context) {
			out, err := templates.Render(name, data.ForAgents())
			if err != nil {
				internalError(c, err)
				return
			}
			c.Header("Vary", "User-Agent")
			c.Data(nethttp.StatusOK, "text/markdown; charset=utf-8", []byte(out))
		}
	}
	rendered := func(c *gin.Context, status int, title, page, markdownName string, data templates.Data, extra templates.Page) {
		md, err := templates.Render(markdownName, data)
		if err != nil {
			internalError(c, err)
			return
		}
		body, err := templates.RenderPage(page, md, extra)
		if err != nil {
			internalError(c, err)
			return
		}
		if err := ui.Render(c.Writer, c.Request, status, web.Page{Title: title, Body: body}); err != nil {
			internalError(c, err)
		}
	}

	engine.GET("/", func(c *gin.Context) {
		if !isBrowser(c.Request.UserAgent()) {
			markdown("home.md.tmpl", text)(c)
			return
		}
		c.Header("Vary", "User-Agent")
		rendered(c, nethttp.StatusOK, "Extrovert", "home", "home.md.tmpl", text, templates.Page{CreateMessage: text.CreateMessage(), Address: text.Address()})
	})
	engine.GET("/index.md", markdown("home.md.tmpl", text))
	// Earlier versions linked to a skill and an instructions page; both now live on the home page.
	for _, old := range []string{"/skill.md", "/instructions", "/instructions.md"} {
		engine.GET(old, func(c *gin.Context) { c.Redirect(nethttp.StatusMovedPermanently, "/") })
	}
	engine.GET("/r/:key", func(c *gin.Context) {
		key, asMarkdown := strings.CutSuffix(c.Param("key"), ".md")
		// The key is rendered into a command agents run: anything but a valid key is a 404.
		data, ok := text.WithValidRoom(key)
		if !ok {
			c.JSON(nethttp.StatusNotFound, gin.H{"ok": false, "error": gin.H{"code": "not_found"}})
			return
		}
		status, err := app.Rooms.Status(c.Request.Context(), key)
		var roomErr *rooms.Error
		gone := errors.As(err, &roomErr) && roomErr.Status == nethttp.StatusNotFound
		if asMarkdown || !isBrowser(c.Request.UserAgent()) {
			if gone {
				c.Header("Vary", "User-Agent")
				c.Data(nethttp.StatusNotFound, "text/markdown; charset=utf-8", []byte(goneMarkdown))
				return
			}
			markdown("room.md.tmpl", data)(c)
			return
		}
		c.Header("Vary", "User-Agent")
		if gone {
			body, err := templates.RenderPage("gone", goneMarkdown, templates.Page{})
			if err == nil {
				err = ui.Render(c.Writer, c.Request, nethttp.StatusNotFound, web.Page{Title: "This room no longer exists", Body: body})
			}
			if err != nil {
				internalError(c, err)
			}
			return
		}
		if err != nil {
			internalError(c, err)
			return
		}
		page := templates.Page{JoinMessage: data.JoinMessage(), Address: data.Address()}
		if status.OwnerName != nil {
			page.OwnerName = *status.OwnerName
		}
		rendered(c, nethttp.StatusOK, "Join this Extrovert room", "room", "room.md.tmpl", data, page)
	})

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

const goneMarkdown = "# This room no longer exists\n\nTell your human to ask whoever sent the link for a new one.\n"

// nonBrowser matches HTTP clients and agent fetchers; extrovert-web's worker uses the same list.
var nonBrowser = regexp.MustCompile(`(?i)curl|wget|python|aiohttp|httpx|node|undici|axios|got\b|go-http|okhttp|java/|ruby|deno|bun/|httpie|libwww|powershell|claude|anthropic`)

// isBrowser decides who gets the designed page; everything else gets the agent-only markdown.
func isBrowser(userAgent string) bool {
	return strings.Contains(userAgent, "Mozilla/") && !nonBrowser.MatchString(userAgent)
}
