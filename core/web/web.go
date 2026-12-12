// Package web serves the UI. Every page's text is rendered server-side (markdown via
// goldmark) and injected into index.html, so agents fetching a URL read real content;
// React mounts over it and adds interaction. In dev, assets and HMR come from Vite.
package web

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	nethttp "net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/yuin/goldmark"
)

//go:embed all:dist
var dist embed.FS

const (
	configMarker = "<!--extrovert:config-->"
	ssrMarker    = "<!--extrovert:ssr-->"
)

// Page is what an HTML route renders.
type Page struct {
	Title    string
	Markdown string
	Room     string
	// JoinMessage is set on room pages: the line a person pastes into Claude Code.
	JoinMessage string
	// CreateMessage is what a person tells their Claude Code to start a room.
	CreateMessage string
}

type UI struct {
	baseURL string
	devURL  string
	assets  nethttp.Handler
	proxy   *httputil.ReverseProxy
}

func New(baseURL, devURL string) (*UI, error) {
	ui := &UI{baseURL: baseURL, devURL: devURL}
	if devURL != "" {
		target, err := url.Parse(devURL)
		if err != nil {
			return nil, err
		}
		ui.proxy = httputil.NewSingleHostReverseProxy(target)
		return ui, nil
	}
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		return nil, err
	}
	ui.assets = nethttp.FileServerFS(sub)
	return ui, nil
}

// Assets serves static files (prod) or proxies to Vite, including its HMR websocket (dev).
func (ui *UI) Assets(w nethttp.ResponseWriter, r *nethttp.Request) {
	if ui.proxy != nil {
		ui.proxy.ServeHTTP(w, r)
		return
	}
	ui.assets.ServeHTTP(w, r)
}

// HasAsset reports whether a production build contains path; dev always defers to Vite.
func (ui *UI) HasAsset(path string) bool {
	if ui.proxy != nil {
		return true
	}
	_, err := fs.Stat(dist, "dist"+path)
	return err == nil && path != "/" && path != "/index.html"
}

// Render writes the injected page.
func (ui *UI) Render(w nethttp.ResponseWriter, r *nethttp.Request, page Page) error {
	shell, err := ui.shell(r)
	if err != nil {
		return err
	}
	var body bytes.Buffer
	if err := goldmark.Convert([]byte(page.Markdown), &body); err != nil {
		return err
	}
	cfg, err := json.Marshal(map[string]any{"baseUrl": ui.baseURL, "dev": ui.devURL != "", "room": page.Room, "joinMessage": page.JoinMessage, "createMessage": page.CreateMessage, "html": body.String()})
	if err != nil {
		return err
	}
	// JSON inside <script>: escape '<' so content can never close the tag.
	safe := strings.ReplaceAll(string(cfg), "<", `<`)
	out := strings.Replace(shell, configMarker,
		fmt.Sprintf("<script>window.__EXTROVERT__=%s</script>", safe), 1)
	out = strings.Replace(out, "<title>extroverted</title>", "<title>"+template.HTMLEscapeString(page.Title)+"</title>", 1)
	out = strings.Replace(out, ssrMarker, body.String(), 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, err = io.WriteString(w, out)
	return err
}

func (ui *UI) shell(r *nethttp.Request) (string, error) {
	if ui.devURL == "" {
		raw, err := dist.ReadFile("dist/index.html")
		if err != nil {
			// No UI build embedded (go test, go run): pages still carry their server-rendered text.
			return fallbackShell, nil
		}
		return string(raw), nil
	}
	// Vite transforms index.html in dev (HMR client, React refresh preamble), so fetch it each time.
	req, err := nethttp.NewRequestWithContext(r.Context(), nethttp.MethodGet, ui.devURL+"/", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "text/html")
	res, err := nethttp.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("vite dev server unreachable at %s: %w", ui.devURL, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	return string(raw), err
}

const fallbackShell = `<!doctype html>
<html lang="en"><head><meta charset="UTF-8"><title>extroverted</title><!--extrovert:config--></head>
<body><main id="ssr"><!--extrovert:ssr--></main></body></html>
`
