// Package templates renders every text written for agents and people: the skill, the
// instructions, room pages and the join message. One renderer, so production and local
// development (which points at a local CLI instead of npx) never drift apart.
package templates

import (
	"bytes"
	"embed"
	"net/url"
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
		return Data{BaseURL: baseURL, CLI: devCLI, Dev: true}
	}
	return Data{BaseURL: baseURL, CLI: ProductionCLI}
}

func (d Data) WithRoom(key string) Data {
	d.Room = key
	return d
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
