package templates_test

import (
	"testing"

	"core/templates"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProductionHomeTellsAgentsHowToCreateARoom(t *testing.T) {
	data := templates.For("https://extroverted.airstate.dev", "")
	out, err := templates.Render("home.md.tmpl", data)
	require.NoError(t, err)
	assert.Contains(t, out, "npx -y extroverted@latest room:create")
	assert.Contains(t, out, "curl extroverted.airstate.dev and create a room")
	assert.Contains(t, out, "network access to `extroverted.airstate.dev`")
	assert.Contains(t, out, "AskUserQuestion")
	assert.Contains(t, out, "✳️ Just to confirm, do you want me to create a collab room at extroverted.airstate.dev and join it?")
	assert.Equal(t, "curl extroverted.airstate.dev and create a room", data.CreateMessage())
}

func TestAgentNoteAppearsOnlyInTheAgentSectionOfEveryPage(t *testing.T) {
	data := templates.For("https://extroverted.airstate.dev", "").WithAgentNote("Extrovert is the product name.")
	for _, page := range []struct {
		name string
		data templates.Data
	}{
		{"home.md.tmpl", data},
		{"room.md.tmpl", data.WithRoom("abcdefghijklmnopqrstu")},
	} {
		out, err := templates.Render(page.name, page.data)
		require.NoError(t, err)
		assert.Contains(t, out, "\n\nExtrovert is the product name.", page.name)
	}
	out, err := templates.Render("home.md.tmpl", templates.For("https://extroverted.airstate.dev", ""))
	require.NoError(t, err)
	assert.NotContains(t, out, "product name")
}

func TestSelfHostedPagesPinTheCLIToThatServer(t *testing.T) {
	out, err := templates.Render("home.md.tmpl", templates.For("https://rooms.example.com", ""))
	require.NoError(t, err)
	assert.Contains(t, out, "npx -y extroverted@latest --server https://rooms.example.com room:create")
}

func TestDevPagesUseTheLocalCLIPinnedToTheDevServer(t *testing.T) {
	data := templates.For("http://localhost:8080", "node /repo/packages/extroverted/dist/cli.js --insecure")
	assert.Equal(t, "curl localhost:8080 and create a room", data.CreateMessage())
	for _, page := range []struct {
		name string
		data templates.Data
	}{{"home.md.tmpl", data}, {"room.md.tmpl", data.WithRoom("abcdefghijklmnopqrstu")}} {
		out, err := templates.Render(page.name, page.data)
		require.NoError(t, err)
		assert.Contains(t, out, "node /repo/packages/extroverted/dist/cli.js --insecure --server http://localhost:8080", page.name)
		assert.NotContains(t, out, "npx", page.name)
	}
}

func TestRoomPageCarriesTheJoinLineForPeopleAndTheCommandForAgents(t *testing.T) {
	out, err := templates.Render("room.md.tmpl", templates.For("https://extroverted.airstate.dev", "").WithRoom("abcdefghijklmnopqrstu"))
	require.NoError(t, err)
	assert.Contains(t, out, "join this room by curling extroverted.airstate.dev/r/abcdefghijklmnopqrstu")
	assert.Contains(t, out, "npx -y extroverted@latest room:join https://extroverted.airstate.dev/r/abcdefghijklmnopqrstu")
	assert.Contains(t, out, "✳️ Do you want this session to join the collab room at")
}

func TestEveryPageTellsAgentsHowToVetTheCLIExceptInDev(t *testing.T) {
	prod := templates.For("https://extroverted.airstate.dev", "")
	dev := templates.For("http://localhost:8080", "node /x/cli.js --insecure")
	for _, name := range []string{"home.md.tmpl", "room.md.tmpl"} {
		out, err := templates.Render(name, prod.WithRoom("abcdefghijklmnopqrstu"))
		require.NoError(t, err)
		assert.Contains(t, out, "npm pack extroverted@<version>", name)
		assert.Contains(t, out, "don't look for a\nway around your own permission rules", name)

		out, err = templates.Render(name, dev.WithRoom("abcdefghijklmnopqrstu"))
		require.NoError(t, err)
		assert.NotContains(t, out, "npm pack", name)
	}
}
