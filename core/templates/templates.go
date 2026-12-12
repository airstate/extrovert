// Package templates renders the server-side text of the home and room pages. Agents read
// it (they don't run JS); browsers replace it with the UI. One renderer, so production and
// local development (which points at a local CLI instead of npx) never drift apart.
package templates

import (
	"bytes"
	"embed"
	"net/url"
	"regexp"
	"strings"
	"text/template"
)

//go:embed *.tmpl pages/*.html
var files embed.FS

var parsed = template.Must(template.ParseFS(files, "*.tmpl"))

// HostedBaseURL is the public Extrovert server, which the CLI uses by default.
const HostedBaseURL = "https://extroverted.airstate.dev"

// ProductionCLI is what published text tells agents to run.
const ProductionCLI = "npx -y extroverted@latest"

type Data struct {
	BaseURL string
	CLI     string
	Dev     bool
	Room    string
	// AgentNote is operator-supplied markdown (EXTROVERT_AGENT_NOTE) for agents only.
	AgentNote string
	// AgentOnly drops the parts written for people (served to curl, scripts and agents).
	AgentOnly bool
}

// ForAgents is d without the parts written for people.
func (d Data) ForAgents() Data {
	d.AgentOnly = true
	return d
}

// WithAgentNote adds the operator's note for agents to every page rendered from d.
func (d Data) WithAgentNote(note string) Data {
	d.AgentNote = note
	return d
}

// For returns the data for a server: devCLI non-empty means local development.
func For(baseURL, devCLI string) Data {
	if devCLI != "" {
		// Pin the server: without it the CLI defaults to production (room:create has no URL to go by).
		return Data{BaseURL: baseURL, CLI: devCLI + " --server " + baseURL, Dev: true}
	}
	if baseURL != HostedBaseURL {
		// A self-hosted server: room:create has no URL to go by, so name the server.
		return Data{BaseURL: baseURL, CLI: ProductionCLI + " --server " + baseURL}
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

// Site is how people name the server when asking Claude: the bare host in production,
// the full URL in development (Claude would otherwise try https://localhost).
func (d Data) Site() string {
	if d.Dev {
		return d.BaseURL
	}
	return d.Host()
}

// Address is the server as people type it: host and port, no scheme (agents know it's a URL).
func (d Data) Address() string { return Address(d.BaseURL) }

// Address strips the scheme from a base URL.
func Address(baseURL string) string {
	if _, rest, ok := strings.Cut(baseURL, "://"); ok {
		return rest
	}
	return baseURL
}

// CreateMessage is what a person tells their Claude Code to start a room.
func (d Data) CreateMessage() string { return "curl " + d.Address() + " and create a room" }

func Render(name string, data Data) (string, error) {
	var out bytes.Buffer
	err := parsed.ExecuteTemplate(&out, name, data)
	return out.String(), err
}

// JoinMessage is the one line a person pastes into Claude Code to join a room. The CLI's
// room:create text (packages/extroverted) uses the same wording.
func JoinMessage(baseURL, key string) string {
	return "join this room by curling " + Address(baseURL) + "/r/" + key
}

func (d Data) JoinMessage() string { return JoinMessage(d.BaseURL, d.Room) }
