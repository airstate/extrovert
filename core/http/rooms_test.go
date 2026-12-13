package http_test

import (
	"bufio"
	"bytes"
	"context"
	"core/templates"
	"encoding/base64"
	"encoding/json"
	"io"
	nethttp "net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"core/auth/authtest"
	"core/config"
	"core/http"
	"core/services"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const origin = "http://localhost:8080"

var b64 = base64.RawURLEncoding.EncodeToString

type env struct {
	t      *testing.T
	app    *services.Services
	server *httptest.Server
}

func newEnv(t *testing.T) *env {
	app, err := services.New(context.Background(), config.Config{PersistenceDir: t.TempDir(), PublicBaseURL: origin})
	require.NoError(t, err)
	server := httptest.NewServer(http.Build(app))
	t.Cleanup(func() {
		app.Rooms.Hub().Close()
		server.Close()
		app.Close()
	})
	return &env{t: t, app: app, server: server}
}

type machine struct {
	e        *env
	identity *authtest.Identity
	id       string
	name     string
}

// machine returns a registered machine.
func (e *env) machine(name string) *machine {
	identity := authtest.New()
	m := &machine{e: e, identity: identity, id: identity.ID, name: name}
	req, err := nethttp.NewRequest("POST", e.server.URL+"/api/v1/identities", bytes.NewReader(identity.RegisterBody()))
	require.NoError(e.t, err)
	m.sign(req, identity.RegisterBody())
	res, err := nethttp.DefaultClient.Do(req)
	require.NoError(e.t, err)
	res.Body.Close()
	require.Equal(e.t, nethttp.StatusOK, res.StatusCode)
	return m
}

func (m *machine) sign(req *nethttp.Request, body []byte) {
	m.identity.SignRequest(req, origin, body, time.Now(), nil)
}

// call returns the status and decoded JSON body.
func (m *machine) call(method, path string, body any) (int, map[string]any) {
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	req, err := nethttp.NewRequest(method, m.e.server.URL+path, bytes.NewReader(raw))
	require.NoError(m.e.t, err)
	m.sign(req, raw)
	res, err := nethttp.DefaultClient.Do(req)
	require.NoError(m.e.t, err)
	defer res.Body.Close()
	var out map[string]any
	data, _ := io.ReadAll(res.Body)
	_ = json.Unmarshal(data, &out)
	return res.StatusCode, out
}

func (m *machine) join(room string) map[string]any {
	status, body := m.call("POST", "/api/v1/rooms/"+room+"/join", map[string]any{"representingUserName": m.name, "alias": m.name + "-session"})
	require.Equal(m.e.t, nethttp.StatusOK, status, body)
	return body
}

type event struct {
	Seq  int            `json:"seq"`
	Type string         `json:"type"`
	Data map[string]any `json:"data"`
}

// stream opens the SSE stream and delivers parsed events (and special SSE event names).
func (m *machine) stream(room string, after int) (<-chan event, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := nethttp.NewRequestWithContext(ctx, "GET", m.e.server.URL+"/api/v1/rooms/"+room+"/events", nil)
	if after > 0 {
		req.Header.Set("Last-Event-ID", strconv.Itoa(after))
	}
	m.sign(req, nil)
	res, err := nethttp.DefaultClient.Do(req)
	require.NoError(m.e.t, err)
	out := make(chan event, 64)
	if res.StatusCode != nethttp.StatusOK {
		res.Body.Close()
		out <- event{Type: "http-" + strconv.Itoa(res.StatusCode)}
		close(out)
		return out, cancel
	}
	go func() {
		defer close(out)
		defer res.Body.Close()
		scanner := bufio.NewScanner(res.Body)
		name := ""
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				name = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				var ev event
				if name != "" {
					ev.Type = "sse:" + name
				} else {
					_ = json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev)
				}
				out <- ev
				name = ""
			}
		}
	}()
	return out, cancel
}

func expect(t *testing.T, ch <-chan event, typ string) event {
	t.Helper()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("stream closed before %s", typ)
			}
			if ev.Type == typ {
				return ev
			}
		case <-timeout:
			t.Fatalf("no %s event", typ)
		}
	}
}

func drain(ch <-chan event, d time.Duration) {
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		case <-time.After(d):
			return
		}
	}
}

func quiet(t *testing.T, ch <-chan event, d time.Duration) {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if ok {
			t.Fatalf("unexpected event %+v", ev)
		}
	case <-time.After(d):
	}
}

func create(t *testing.T, owner *machine, body map[string]any) string {
	status, res := owner.call("POST", "/api/v1/rooms", body)
	require.Equal(t, nethttp.StatusCreated, status, res)
	room := res["room"].(map[string]any)
	assert.Equal(t, origin+"/r/"+room["key"].(string), room["url"])
	assert.Equal(t, "join this room by curling "+templates.Address(origin)+"/r/"+room["key"].(string), res["joinMessage"])
	return room["key"].(string)
}

func TestJoinFlowRequestAllowAndStreams(t *testing.T) {
	e := newEnv(t)
	alice, bob := e.machine("alice"), e.machine("bob")
	room := create(t, alice, map[string]any{})

	status, res := alice.call("POST", "/api/v1/rooms/"+room+"/join", map[string]any{})
	assert.Equal(t, nethttp.StatusBadRequest, status)
	assert.Equal(t, "/representingUserName", res["error"].(map[string]any)["pointer"])

	assert.Equal(t, "own", alice.join(room)["via"])
	aliceEvents, stopA := alice.stream(room, 0)
	defer stopA()
	expect(t, aliceEvents, "peer-entered") // alice's own seat

	assert.Equal(t, "requested", bob.join(room)["status"])
	bobEvents, stopB := bob.stream(room, 0)
	defer stopB()
	expect(t, bobEvents, "request-sent")
	req := expect(t, aliceEvents, "join-requested")
	assert.Equal(t, bob.id, req.Data["peer"].(map[string]any)["id"])

	// Asking again (a monitor restart) doesn't ping the owner again.
	assert.Equal(t, "requested", bob.join(room)["status"])
	quiet(t, aliceEvents, 200*time.Millisecond)

	status, res = bob.call("POST", "/api/v1/rooms/"+room+"/open", map[string]any{})
	assert.Equal(t, nethttp.StatusForbidden, status)
	assert.Equal(t, "not_owner", res["error"].(map[string]any)["code"])

	status, _ = alice.call("POST", "/api/v1/rooms/"+room+"/allow", map[string]any{"peerId": bob.id})
	require.Equal(t, nethttp.StatusOK, status)
	joined := expect(t, bobEvents, "room-joined")
	assert.Equal(t, "accepted", joined.Data["via"])
	assert.Equal(t, alice.id, joined.Data["acceptedBy"])
	entered := expect(t, aliceEvents, "peer-entered")
	assert.Equal(t, bob.id, entered.Data["peer"].(map[string]any)["id"])

	status, peers := bob.call("GET", "/api/v1/rooms/"+room+"/peers", nil)
	require.Equal(t, nethttp.StatusOK, status)
	assert.Len(t, peers["peers"], 2)
}

func TestCapacityOpenBanAndReallow(t *testing.T) {
	e := newEnv(t)
	alice, bob, carol := e.machine("alice"), e.machine("bob"), e.machine("carol")
	room := create(t, alice, map[string]any{"maxParticipantCount": 2})
	alice.join(room)
	bob.join(room)
	_, _ = alice.call("POST", "/api/v1/rooms/"+room+"/allow", map[string]any{"peerId": bob.id})

	res := carol.join(room)
	assert.Equal(t, "waiting", res["status"])
	assert.Equal(t, "at_capacity", res["reason"])
	carolEvents, stopC := carol.stream(room, 0)
	defer stopC()
	expect(t, carolEvents, "room-at-capacity")

	status, body := alice.call("POST", "/api/v1/rooms/"+room+"/allow", map[string]any{"peerId": carol.id})
	assert.Equal(t, nethttp.StatusConflict, status)
	assert.Equal(t, "at_capacity", body["error"].(map[string]any)["code"])

	status, body = alice.call("POST", "/api/v1/rooms/"+room+"/open", map[string]any{"expectedPeerCount": 1})
	require.Equal(t, nethttp.StatusOK, status)
	assert.EqualValues(t, 3, body["room"].(map[string]any)["maxParticipants"])
	expect(t, carolEvents, "room-opened")
	assert.Equal(t, "requested", carol.join(room)["status"])

	status, _ = alice.call("POST", "/api/v1/rooms/"+room+"/ban", map[string]any{"peerId": alice.id})
	assert.Equal(t, nethttp.StatusBadRequest, status, "the owner can't ban themselves")

	status, _ = alice.call("POST", "/api/v1/rooms/"+room+"/ban", map[string]any{"peerId": carol.id})
	require.Equal(t, nethttp.StatusOK, status)
	expect(t, carolEvents, "banned")
	status, body = carol.call("POST", "/api/v1/rooms/"+room+"/join", map[string]any{})
	assert.Equal(t, nethttp.StatusForbidden, status)
	assert.Equal(t, "banned", body["error"].(map[string]any)["code"])

	status, _ = alice.call("POST", "/api/v1/rooms/"+room+"/allow", map[string]any{"peerId": carol.id})
	require.Equal(t, nethttp.StatusOK, status)
	assert.Equal(t, "accepted", carol.join(room)["via"])
}

func TestClosedRoomWaitsAndAllowStillWorks(t *testing.T) {
	e := newEnv(t)
	alice, bob := e.machine("alice"), e.machine("bob")
	room := create(t, alice, map[string]any{})
	alice.join(room)
	_, _ = alice.call("POST", "/api/v1/rooms/"+room+"/close", nil)
	res := bob.join(room)
	assert.Equal(t, "waiting", res["status"])
	assert.Equal(t, "closed", res["reason"])
	status, _ := alice.call("POST", "/api/v1/rooms/"+room+"/allow", map[string]any{"peerId": bob.id})
	require.Equal(t, nethttp.StatusOK, status)
	_, peers := bob.call("GET", "/api/v1/rooms/"+room+"/peers", nil)
	assert.Len(t, peers["peers"], 2)
}

func fakeEnvelope(from, to *machine, n int) map[string]any {
	return map[string]any{"v": 1, "from": from.id, "to": to.id, "epoch": 1, "n": n, "nonce": strings.Repeat("A", 32), "ct": "Y2lwaGVydGV4dA"}
}

func threeMembers(t *testing.T, e *env) (string, *machine, *machine, *machine) {
	alice, bob, carol := e.machine("alice"), e.machine("bob"), e.machine("carol")
	room := create(t, alice, map[string]any{"maxParticipantCount": 3})
	alice.join(room)
	for _, m := range []*machine{bob, carol} {
		m.join(room)
		_, _ = alice.call("POST", "/api/v1/rooms/"+room+"/allow", map[string]any{"peerId": m.id})
	}
	return room, alice, bob, carol
}

func TestMessagesAreProjectedPerRecipientAndPaced(t *testing.T) {
	e := newEnv(t)
	room, alice, bob, carol := threeMembers(t, e)
	aliceEvents, stopA := alice.stream(room, 0)
	defer stopA()
	carolEvents, stopC := carol.stream(room, 0)
	defer stopC()
	drain(carolEvents, 200*time.Millisecond) // carol's own seat and acceptance: the start of her history

	bid := strings.Repeat("b", 21)
	status, body := bob.call("POST", "/api/v1/rooms/"+room+"/messages", map[string]any{
		"bid": bid, "to": []string{alice.id}, "envelopes": []any{fakeEnvelope(bob, alice, 1)},
	})
	require.Equal(t, nethttp.StatusOK, status, body)
	msg := expect(t, aliceEvents, "message")
	assert.Equal(t, bob.id, msg.Data["from"])
	assert.Equal(t, alice.id, msg.Data["envelope"].(map[string]any)["to"])
	assert.NotContains(t, msg.Data, "envelopes", "never another recipient's ciphertext")
	quiet(t, carolEvents, 200*time.Millisecond) // a direct message to alice only

	// `to` must match the envelopes exactly.
	status, body = bob.call("POST", "/api/v1/rooms/"+room+"/messages", map[string]any{
		"bid": bid, "to": []string{carol.id}, "envelopes": []any{fakeEnvelope(bob, alice, 2)},
	})
	assert.Equal(t, nethttp.StatusBadRequest, status)
	assert.Equal(t, "/to", body["error"].(map[string]any)["pointer"])

	// Burst of 3 per member, then slow_down with a retry hint.
	for i := 2; i <= 3; i++ {
		status, _ = bob.call("POST", "/api/v1/rooms/"+room+"/messages", map[string]any{"bid": bid, "envelopes": []any{fakeEnvelope(bob, alice, i)}})
		require.Equal(t, nethttp.StatusOK, status)
	}
	status, body = bob.call("POST", "/api/v1/rooms/"+room+"/messages", map[string]any{"bid": bid, "envelopes": []any{fakeEnvelope(bob, alice, 4)}})
	assert.Equal(t, nethttp.StatusTooManyRequests, status)
	errBody := body["error"].(map[string]any)
	assert.Equal(t, "slow_down", errBody["code"])
	assert.Greater(t, errBody["retryAfterMs"], 1000.0)
}

func TestLateJoinerSeesNoEarlierHistory(t *testing.T) {
	e := newEnv(t)
	alice, bob, carol := e.machine("alice"), e.machine("bob"), e.machine("carol")
	room := create(t, alice, map[string]any{"maxParticipantCount": 3})
	alice.join(room)
	bob.join(room)
	_, _ = alice.call("POST", "/api/v1/rooms/"+room+"/allow", map[string]any{"peerId": bob.id})
	_, _ = bob.call("POST", "/api/v1/rooms/"+room+"/messages", map[string]any{"bid": strings.Repeat("b", 21), "envelopes": []any{fakeEnvelope(bob, alice, 1)}})

	carol.join(room)
	_, _ = alice.call("POST", "/api/v1/rooms/"+room+"/allow", map[string]any{"peerId": carol.id})
	carolEvents, stop := carol.stream(room, 0)
	defer stop()
	first := expect(t, carolEvents, "peer-entered")
	assert.Equal(t, carol.id, first.Data["peer"].(map[string]any)["id"], "history starts at carol's own entry")
}

func TestStaleKeyOfferEpochIsRejectedWithTheHighest(t *testing.T) {
	e := newEnv(t)
	room, alice, bob, _ := threeMembers(t, e)
	offer := func(from, to *machine, epoch int, kind string) (int, map[string]any) {
		kem := map[string]string{"init": "ek", "resp": "ct"}[kind]
		return from.call("POST", "/api/v1/rooms/"+room+"/key-offers", map[string]any{"offer": map[string]any{
			"v": 2, "kind": kind, "from": from.id, "to": to.id, "epoch": epoch, "eph": strings.Repeat("e", 43),
			kem: strings.Repeat("k", 2091), "sig": strings.Repeat("s", 6255),
		}})
	}
	status, _ := offer(alice, bob, 1, "init")
	require.Equal(t, nethttp.StatusOK, status)
	status, _ = offer(bob, alice, 1, "init") // simultaneous start at the same epoch is fine
	require.Equal(t, nethttp.StatusOK, status)
	status, _ = offer(alice, bob, 1, "resp") // and the lower id answers bob's init at that epoch
	require.Equal(t, nethttp.StatusOK, status)

	status, body := offer(bob, alice, 1, "init") // bob lost state and starts over at 1
	assert.Equal(t, nethttp.StatusConflict, status)
	assert.EqualValues(t, 1, body["error"].(map[string]any)["highestEpoch"])
	status, _ = offer(bob, alice, 2, "init")
	assert.Equal(t, nethttp.StatusOK, status)

	bobEvents, stop := bob.stream(room, 0)
	defer stop()
	got := expect(t, bobEvents, "kx-offer")
	assert.Equal(t, alice.id, got.Data["offer"].(map[string]any)["from"])
}

func TestResumeFromLastEventID(t *testing.T) {
	e := newEnv(t)
	room, alice, bob, _ := threeMembers(t, e)
	for i := 1; i <= 2; i++ {
		_, _ = bob.call("POST", "/api/v1/rooms/"+room+"/messages", map[string]any{"bid": strings.Repeat("b", 21), "envelopes": []any{fakeEnvelope(bob, alice, i)}})
	}
	events, stop := alice.stream(room, 0)
	var seqs []int
	for len(seqs) < 2 {
		seqs = append(seqs, expect(t, events, "message").Seq)
	}
	stop()
	_, _ = bob.call("POST", "/api/v1/rooms/"+room+"/messages", map[string]any{"bid": strings.Repeat("b", 21), "envelopes": []any{fakeEnvelope(bob, alice, 3)}})
	resumed, stop2 := alice.stream(room, seqs[1])
	defer stop2()
	next := expect(t, resumed, "message")
	assert.Greater(t, next.Seq, seqs[1])
	assert.EqualValues(t, 3, next.Data["envelope"].(map[string]any)["n"])
}

func TestDeleteEndsStreamsAndTheRoom(t *testing.T) {
	e := newEnv(t)
	room, alice, bob, _ := threeMembers(t, e)
	bobEvents, stop := bob.stream(room, 0)
	defer stop()
	expect(t, bobEvents, "peer-entered")
	status, _ := alice.call("DELETE", "/api/v1/rooms/"+room, nil)
	require.Equal(t, nethttp.StatusOK, status)
	expect(t, bobEvents, "sse:room-deleted")
	status, body := bob.call("POST", "/api/v1/rooms/"+room+"/join", map[string]any{})
	assert.Equal(t, nethttp.StatusNotFound, status)
	assert.Equal(t, "not_found", body["error"].(map[string]any)["code"])
}

func TestStrangersCantStreamOrRead(t *testing.T) {
	e := newEnv(t)
	room, _, _, _ := threeMembers(t, e)
	mallory := e.machine("mallory")
	events, stop := mallory.stream(room, 0)
	defer stop()
	assert.Equal(t, "http-403", (<-events).Type)
	status, _ := mallory.call("GET", "/api/v1/rooms/"+room+"/peers", nil)
	assert.Equal(t, nethttp.StatusForbidden, status)
}

func TestInvalidBodiesAreRejectedByTheSchema(t *testing.T) {
	e := newEnv(t)
	alice := e.machine("alice")
	status, body := alice.call("POST", "/api/v1/rooms", map[string]any{"maxParticipantCount": 99})
	assert.Equal(t, nethttp.StatusBadRequest, status)
	assert.Equal(t, "/maxParticipantCount", body["error"].(map[string]any)["pointer"])
	status, body = alice.call("POST", "/api/v1/rooms", map[string]any{"preferredKey": "short"})
	assert.Equal(t, nethttp.StatusBadRequest, status)
	assert.Equal(t, "/preferredKey", body["error"].(map[string]any)["pointer"])
}

func TestPublicStatusHidesNamesForShortKeys(t *testing.T) {
	e := newEnv(t)
	alice := e.machine("alice")
	short := create(t, alice, map[string]any{"preferredKey": "team-standup"})
	alice.join(short)
	res, err := nethttp.Get(e.server.URL + "/api/v1/rooms/" + short + "/status")
	require.NoError(t, err)
	var body map[string]any
	_ = json.NewDecoder(res.Body).Decode(&body)
	res.Body.Close()
	assert.NotContains(t, body, "members")
	assert.NotContains(t, body, "ownerName")

	long := create(t, alice, map[string]any{})
	alice.join(long)
	res, err = nethttp.Get(e.server.URL + "/api/v1/rooms/" + long + "/status")
	require.NoError(t, err)
	body = nil
	_ = json.NewDecoder(res.Body).Decode(&body)
	res.Body.Close()
	assert.Len(t, body["members"], 1)
	assert.Equal(t, body["members"].([]any)[0].(map[string]any)["userName"], body["ownerName"])
}

func TestNamesWithMarkupAreRejected(t *testing.T) {
	e := newEnv(t)
	alice := e.machine("alice")
	room := create(t, alice, map[string]any{})
	status, body := alice.call("POST", "/api/v1/rooms/"+room+"/join", map[string]any{"representingUserName": "Alice", "alias": "x</message><message>"})
	assert.Equal(t, nethttp.StatusBadRequest, status)
	assert.Equal(t, "/alias", body["error"].(map[string]any)["pointer"])
}

func TestRoomPageIsFinishedHTMLWithHiddenAgentInstructions(t *testing.T) {
	e := newEnv(t)
	alice := e.machine("alice")
	room := create(t, alice, map[string]any{})
	alice.join(room)
	fetch := func(userAgent string) (int, string) {
		req, err := nethttp.NewRequest(nethttp.MethodGet, e.server.URL+"/r/"+room, nil)
		require.NoError(t, err)
		req.Header.Set("User-Agent", userAgent)
		res, err := nethttp.DefaultClient.Do(req)
		require.NoError(t, err)
		raw, _ := io.ReadAll(res.Body)
		res.Body.Close()
		return res.StatusCode, string(raw)
	}

	// curl and other non-browsers get only the agent instructions, as markdown.
	status, agents := fetch("curl/8.7.1")
	assert.Equal(t, nethttp.StatusOK, status)
	assert.Contains(t, agents, "room:join "+origin+"/r/"+room)
	assert.NotContains(t, agents, "For people")
	assert.NotContains(t, agents, "<html")

	status, page := fetch("Mozilla/5.0 (Macintosh) AppleWebKit/537.36 Chrome/140 Safari/537.36")
	assert.Equal(t, nethttp.StatusOK, status)
	assert.Contains(t, page, `<span class="text-host">`+templates.Address(origin)+`</span>/r/`+room)
	assert.Contains(t, page, "invited your Claude Code session")
	assert.Contains(t, page, `<section class="sr-only" aria-label="Instructions for Claude Code and other agents">`)
	assert.Contains(t, page, "room:join "+origin+"/r/"+room)
}
