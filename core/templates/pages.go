package templates

import (
	"bytes"
	htmltemplate "html/template"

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
