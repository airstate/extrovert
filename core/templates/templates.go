// Package templates renders every text written for agents and people: the skill, the
// instructions, room pages and the join message. One renderer, so production and local
// development (which points at a local CLI instead of npx) never drift apart.
package templates

import (
	"bytes"
	"embed"
	"net/url"
	"regexp"
	"text/template"
)

//go:embed *.tmpl
var files embed.FS

var parsed = template.Must(template.ParseFS(files, "*.tmpl"))

// ProductionCLI is what published text tells agents to run.
const ProductionCLI = "npx -y extroverted@latest"

// MaxMessageBytes mirrors the CLI's per-message cap.
const MaxMessageBytes = 4096

type Data struct {
	BaseURL string
	CLI     string
	Dev     bool
	Room    string
}

// For returns the data for a server: devCLI non-empty means local development.
func For(baseURL, devCLI string) Data {
	if devCLI != "" {
		// Pin the server: without it the CLI defaults to production (room:create has no URL to go by).
		return Data{BaseURL: baseURL, CLI: devCLI + " --server " + baseURL, Dev: true}
	}
	return Data{BaseURL: baseURL, CLI: ProductionCLI}
}

var roomKey = regexp.MustCompile(`^[A-Za-z0-9_-]{12,64}$`)

// WithValidRoom sets the room only if key is a well-formed room key: it ends up inside
// commands agents run, so nothing else may reach a template.
func (d Data) WithValidRoom(key string) (Data, bool) {
	if !roomKey.MatchString(key) {
		return d, false
	}
	d.Room = key
	return d, true
}

// WithRoom is WithValidRoom for keys already validated (tests, generated keys); it panics otherwise.
func (d Data) WithRoom(key string) Data {
	out, ok := d.WithValidRoom(key)
	if !ok {
		panic("templates: invalid room key " + key)
	}
	return out
}

func (d Data) Host() string {
	u, err := url.Parse(d.BaseURL)
	if err != nil {
		return d.BaseURL
	}
	return u.Hostname()
}

func (d Data) MaxMessageBytes() int { return MaxMessageBytes }

func Render(name string, data Data) (string, error) {
	var out bytes.Buffer
	err := parsed.ExecuteTemplate(&out, name, data)
	return out.String(), err
}

// JoinMessage is the one line a person pastes into Claude Code to join a room. Room pages,
// room:create and the UI all use it, so the wording lives only here.
func JoinMessage(baseURL, key string) string {
	return "Install the extroverted Claude Code skill as described at " + baseURL + "/instructions if it isn't installed, then join the room " + baseURL + "/r/" + key
}

func (d Data) JoinMessage() string { return JoinMessage(d.BaseURL, d.Room) }
