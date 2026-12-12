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
	app, err := services.New(context.Background(), config.Config{PersistenceDir: t.TempDir()})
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

func TestHelloCountsVisits(t *testing.T) {
	app := newApp(t)

	first := get(t, app, "/")
	require.Equal(t, nethttp.StatusOK, first.Code)
	assert.Equal(t, "hello world (visit #1)\n", first.Body.String())

	second := get(t, app, "/")
	assert.Equal(t, "hello world (visit #2)\n", second.Body.String())
}

func TestHealth(t *testing.T) {
	recorder := get(t, newApp(t), "/health")
	require.Equal(t, nethttp.StatusOK, recorder.Code)
	assert.JSONEq(t, `{"ok":true}`, recorder.Body.String())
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
