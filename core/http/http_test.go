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

func get(t *testing.T, app *services.Services, path string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	http.Build(app).ServeHTTP(recorder, httptest.NewRequest(nethttp.MethodGet, path, nil))
	return recorder
}

func TestLandingPageIsServerRendered(t *testing.T) {
	recorder := get(t, newApp(t), "/")
	require.Equal(t, nethttp.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "<h1>extroverted</h1>")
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
	for path, want := range map[string]string{
		"/":                           "room:create",
		"/index.md":                   "# extroverted",
		"/r/abcdefghijklmnopqrstu.md": "join this room by curling http://localhost:8080/r/abcdefghijklmnopqrstu",
	} {
		recorder := get(t, app, path)
		require.Equal(t, nethttp.StatusOK, recorder.Code, path)
		assert.Contains(t, recorder.Body.String(), want, path)
	}
	assert.Equal(t, "text/markdown; charset=utf-8", get(t, app, "/index.md").Header().Get("Content-Type"))

	gone := get(t, app, "/r/abcdefghijklmnopqrstu")
	assert.Equal(t, nethttp.StatusNotFound, gone.Code)
	assert.Contains(t, gone.Body.String(), "This room no longer exists")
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
