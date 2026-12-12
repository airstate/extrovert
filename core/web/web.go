// Package web serves the UI shell. Pages are rendered server-side and injected into
// index.html, whose stylesheet loads in <head>, so nothing is painted unstyled. JS only adds
// copy-to-clipboard. In dev, assets and HMR come from Vite.
package web

import (
	"embed"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	nethttp "net/http"
	"net/http/httputil"
	"net/url"
	"strings"
)

//go:embed all:dist
var dist embed.FS

const ssrMarker = "<!--extrovert:ssr-->"

// Page is a finished, server-rendered page (see templates.RenderPage).
type Page struct {
	Title string
	Body  template.HTML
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
func (ui *UI) Render(w nethttp.ResponseWriter, r *nethttp.Request, status int, page Page) error {
	shell, err := ui.shell(r)
	if err != nil {
		return err
	}
	out := strings.Replace(shell, "<title>extroverted</title>", "<title>"+template.HTMLEscapeString(page.Title)+"</title>", 1)
	out = strings.Replace(out, ssrMarker, string(page.Body), 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(status)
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
<html lang="en"><head><meta charset="UTF-8"><title>extroverted</title></head>
<body><main id="ssr"><!--extrovert:ssr--></main></body></html>
`
