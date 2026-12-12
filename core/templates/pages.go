package templates

import (
	"bytes"
	htmltemplate "html/template"
	"strings"

	"github.com/yuin/goldmark"
)

// Pages are the finished HTML people see. Agent text rides along in an sr-only section,
// so the HTML always has both and CSS alone decides what people see: nothing flashes.
var pages = htmltemplate.Must(htmltemplate.ParseFS(files, "pages/*.html"))

type Page struct {
	// Agent is the page's markdown (home.md.tmpl, room.md.tmpl), rendered to HTML.
	Agent         htmltemplate.HTML
	CreateMessage string
	JoinMessage   string
	OwnerName     string
	// Address is the host[:port] highlighted inside the copy line.
	Address string
}

// Line is a copy line with its address wrapped for highlighting; copying still yields plain text.
func (p Page) Line(message string) htmltemplate.HTML {
	before, after, ok := strings.Cut(message, p.Address)
	if p.Address == "" || !ok {
		return htmltemplate.HTML(htmltemplate.HTMLEscapeString(message)) //nolint:gosec
	}
	return htmltemplate.HTML(htmltemplate.HTMLEscapeString(before) + //nolint:gosec
		`<span class="text-host">` + htmltemplate.HTMLEscapeString(p.Address) + `</span>` +
		htmltemplate.HTMLEscapeString(after))
}

// RenderPage renders page ("home", "room", "gone") with agentMarkdown as its agent section.
func RenderPage(page string, agentMarkdown string, data Page) (htmltemplate.HTML, error) {
	var agent bytes.Buffer
	if err := goldmark.Convert([]byte(agentMarkdown), &agent); err != nil {
		return "", err
	}
	// goldmark escapes raw HTML by default, so the markdown can't inject markup.
	data.Agent = htmltemplate.HTML(agent.String()) //nolint:gosec
	var out bytes.Buffer
	if err := pages.ExecuteTemplate(&out, page, data); err != nil {
		return "", err
	}
	return htmltemplate.HTML(out.String()), nil //nolint:gosec
}
