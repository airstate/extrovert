package http_test

import (
	"context"
	"encoding/json"
	nethttp "net/http"
	"net/http/httptest"
	"testing"

	"core/config"
	"core/http"
	"core/services"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newApp(t *testing.T) *services.Services {
	t.Helper()
	app, err := services.New(context.Background(), config.Config{PersistenceDir: t.TempDir(), PublicBaseURL: "http://localhost:8080"})
	require.NoError(t, err)
	t.Cleanup(app.Close)
	return app
}

const browserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_5) AppleWebKit/537.36 Chrome/140 Safari/537.36"

func get(t *testing.T, app *services.Services, path string) *httptest.ResponseRecorder {
	return getAs(t, app, path, "curl/8.7.1")
}

func getAs(t *testing.T, app *services.Services, path, userAgent string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(nethttp.MethodGet, path, nil)
	req.Header.Set("User-Agent", userAgent)
	http.Build(app).ServeHTTP(recorder, req)
	return recorder
}

func TestLandingPageIsServerRendered(t *testing.T) {
	recorder := getAs(t, newApp(t), "/", browserUA)
	require.Equal(t, nethttp.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "<h1>Extrovert</h1>")
	assert.Contains(t, recorder.Header().Get("Vary"), "User-Agent")
}

func TestHealth(t *testing.T) {
	recorder := get(t, newApp(t), "/health")
	require.Equal(t, nethttp.StatusOK, recorder.Code)
	assert.JSONEq(t, `{"ok":true,"commit":"dev"}`, recorder.Body.String())
}

func TestHealthFailsWhenDatabaseIsGone(t *testing.T) {
	app := newApp(t)
	require.NoError(t, app.DB.Close())

	recorder := get(t, app, "/health")
	assert.Equal(t, nethttp.StatusServiceUnavailable, recorder.Code)
}

func TestUnknownRouteUsesTheErrorEnvelope(t *testing.T) {
	recorder := get(t, newApp(t), "/nope")
	require.Equal(t, nethttp.StatusNotFound, recorder.Code)

	var body struct {
		OK    bool `json:"ok"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
	assert.False(t, body.OK)
	assert.Equal(t, "not_found", body.Error.Code)
}

func TestRequestIDIsEchoed(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(nethttp.MethodGet, "/health", nil)
	request.Header.Set("X-Request-Id", "abc123")
	http.Build(newApp(t)).ServeHTTP(recorder, request)
	assert.Equal(t, "abc123", recorder.Header().Get("X-Request-Id"))
}

func TestAgentReadableRoutes(t *testing.T) {
	app := newApp(t)
	agents := get(t, app, "/")
	require.Equal(t, nethttp.StatusOK, agents.Code)
	assert.Equal(t, "text/markdown; charset=utf-8", agents.Header().Get("Content-Type"))
	assert.Contains(t, agents.Body.String(), "room:create")
	assert.NotContains(t, agents.Body.String(), "For people")

	// The .md version is the whole page, for anyone.
	full := getAs(t, app, "/index.md", browserUA)
	require.Equal(t, nethttp.StatusOK, full.Code)
	assert.Equal(t, "text/markdown; charset=utf-8", full.Header().Get("Content-Type"))
	assert.Contains(t, full.Body.String(), "room:create")
	assert.Contains(t, full.Body.String(), "For people")

	for _, ua := range []string{"curl/8.7.1", browserUA} {
		gone := getAs(t, app, "/r/abcdefghijklmnopqrstu", ua)
		assert.Equal(t, nethttp.StatusNotFound, gone.Code, ua)
		assert.Contains(t, gone.Body.String(), "This room no longer exists", ua)
	}
}

func TestOldSkillAndInstructionsLinksRedirectHome(t *testing.T) {
	app := newApp(t)
	for _, path := range []string{"/skill.md", "/instructions", "/instructions.md"} {
		recorder := get(t, app, path)
		assert.Equal(t, nethttp.StatusMovedPermanently, recorder.Code, path)
		assert.Equal(t, "/", recorder.Header().Get("Location"), path)
	}
}

func TestRoomPagesRejectMalformedKeys(t *testing.T) {
	app := newApp(t)
	for _, path := range []string{"/r/short", "/r/abcdefghijkl%20%26%26%20rm%20-rf", "/r/abcdefghijkl$(id).md"} {
		assert.Equal(t, nethttp.StatusNotFound, get(t, app, path).Code, path)
	}
}
