package stream_test

import (
	"sync"
	"testing"
	"time"

	"core/stream"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type presenceLog struct {
	mu     sync.Mutex
	events []string
}

func (p *presenceLog) record(room, machine string, present bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	state := "left"
	if present {
		state = "back"
	}
	p.events = append(p.events, machine+":"+state)
}

func (p *presenceLog) get() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.events...)
}

func TestNotifyWakesWaitersOnce(t *testing.T) {
	h := stream.NewHub(time.Second, nil)
	ch := h.Changed("r")
	h.Notify("r")
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("not woken")
	}
	select {
	case <-h.Changed("r"):
		t.Fatal("fresh channel should be open")
	default:
	}
}

func TestPresenceGraceHidesQuickReconnects(t *testing.T) {
	log := &presenceLog{}
	h := stream.NewHub(80*time.Millisecond, log.record)

	a := h.Subscribe("r", "alice")
	h.Unsubscribe(a)
	assert.True(t, h.Present("r", "alice"), "inside grace")
	h.Unsubscribe(h.Subscribe("r", "alice")) // monitor restart within grace
	time.Sleep(40 * time.Millisecond)
	b := h.Subscribe("r", "alice")
	time.Sleep(120 * time.Millisecond)
	assert.Empty(t, log.get(), "no churn while reconnecting")

	h.Unsubscribe(b)
	require.Eventually(t, func() bool { return len(log.get()) == 1 }, time.Second, 5*time.Millisecond)
	assert.False(t, h.Present("r", "alice"))
	h.Subscribe("r", "alice")
	assert.Equal(t, []string{"alice:left", "alice:back"}, log.get())
}

func TestTwoStreamsFromOneMachineCountAsOne(t *testing.T) {
	log := &presenceLog{}
	h := stream.NewHub(30*time.Millisecond, log.record)
	a := h.Subscribe("r", "alice")
	b := h.Subscribe("r", "alice")
	h.Unsubscribe(a)
	time.Sleep(80 * time.Millisecond)
	assert.Empty(t, log.get())
	assert.True(t, h.Present("r", "alice"))
	h.Unsubscribe(b)
}

func TestKickAndDeleteEndStreamsWithoutPresenceEvents(t *testing.T) {
	log := &presenceLog{}
	h := stream.NewHub(20*time.Millisecond, log.record)
	a := h.Subscribe("r", "alice")
	b := h.Subscribe("r", "bob")
	h.Kick("r", "bob")
	<-b.Done
	assert.Equal(t, "kicked", b.Reason)
	h.Unsubscribe(b)
	h.CloseRoom("r")
	<-a.Done
	assert.Equal(t, "deleted", a.Reason)
	h.Unsubscribe(a)
	time.Sleep(60 * time.Millisecond)
	assert.Empty(t, log.get())
	assert.False(t, h.HasLive("r"))
}

func TestCloseEndsCurrentAndFutureStreams(t *testing.T) {
	h := stream.NewHub(time.Second, nil)
	a := h.Subscribe("r", "alice")
	h.Close()
	<-a.Done
	assert.Equal(t, "shutdown", a.Reason)
	late := h.Subscribe("r", "bob")
	<-late.Done
}
