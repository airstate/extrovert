package http

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	nethttp "net/http"
	"strconv"
	"sync"
	"time"

	"core/auth"
	"core/rooms"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
)

const (
	pingEvery = 15 * time.Second
	// Below Railway's ~15 min cut (S1); the client reconnects silently on event: reconnect.
	rollover       = 10 * time.Minute
	maxStreamsIP   = 20
	maxStreamsRoom = 32
)

// sseLimits caps concurrent streams per IP and per room.
type sseLimits struct {
	mu   sync.Mutex
	ip   map[string]int
	room map[string]int
}

func newSSELimits() *sseLimits { return &sseLimits{ip: map[string]int{}, room: map[string]int{}} }

func (l *sseLimits) acquire(ip, room string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ip[ip] >= maxStreamsIP || l.room[room] >= maxStreamsRoom {
		return false
	}
	l.ip[ip]++
	l.room[room]++
	return true
}

func (l *sseLimits) release(ip, room string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ip[ip]--; l.ip[ip] <= 0 {
		delete(l.ip, ip)
	}
	if l.room[room]--; l.room[room] <= 0 {
		delete(l.room, room)
	}
}

// events streams the caller's view of the room log. Every event is checked against the
// schema before it is written, and resumes from Last-Event-ID.
func (h *handlers) events(c *gin.Context) {
	ctx := c.Request.Context()
	caller := auth.From(c)
	key := c.Param("key")
	after, _ := strconv.ParseInt(c.GetHeader("Last-Event-ID"), 10, 64)

	reader, err := h.app.Rooms.OpenReader(ctx, caller, key, after)
	if err != nil {
		writeError(c, err)
		return
	}
	ip := clientIP(c)
	if !h.sse.acquire(ip, key) {
		writeError(c, &rooms.Error{Status: nethttp.StatusTooManyRequests, Code: "rate_limited", RetryAfterMs: 5000})
		return
	}
	defer h.sse.release(ip, key)

	hub := h.app.Rooms.Hub()
	sub := hub.Subscribe(key, caller.ID)
	defer hub.Unsubscribe(sub)

	w := c.Writer
	header := w.Header()
	header.Set("Content-Type", "text/event-stream")
	header.Set("Cache-Control", "no-cache, no-transform")
	header.Set("X-Accel-Buffering", "no")
	header.Set("Connection", "keep-alive")
	w.WriteHeader(nethttp.StatusOK)
	write := func(format string, args ...any) bool {
		if _, err := fmt.Fprintf(w, format, args...); err != nil {
			return false
		}
		w.Flush()
		return true
	}
	if !write(": open\n\n") {
		return
	}

	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	deadline := time.NewTimer(rollover)
	defer deadline.Stop()

	for {
		changed := hub.Changed(key)
		batch, err := h.app.Rooms.Next(ctx, reader)
		if err != nil {
			// Banned or the room is gone: the client treats the next 4xx as final.
			if _, ok := err.(*rooms.Error); !ok {
				log.Error().Err(err).Str("room", key).Msg("stream read")
			}
			return
		}
		for _, ev := range batch {
			raw, err := json.Marshal(ev)
			if err != nil {
				log.Error().Err(err).Msg("encode event")
				return
			}
			if problems, verr := h.app.Validator.Validate("events/envelope.json", raw); verr != nil || len(problems) > 0 {
				log.Error().Err(verr).Str("type", string(ev.Type)).Str("at", firstPointer(problems)).Msg("event violates schema; not sent")
				continue
			}
			data, _ := json.Marshal(ev.Data)
			if problems, verr := h.app.Validator.Validate("events/"+string(ev.Type)+".json", data); verr != nil || len(problems) > 0 {
				log.Error().Err(verr).Str("type", string(ev.Type)).Str("at", firstPointer(problems)).Msg("event data violates schema; not sent")
				continue
			}
			if !write("id: %d\ndata: %s\n\n", ev.Seq, raw) {
				return
			}
		}
		if len(batch) > 0 {
			continue // drain before waiting
		}

		select {
		case <-ctx.Done():
			return
		case <-changed:
		case <-ping.C:
			if !write(": ping\n\n") {
				return
			}
		case <-deadline.C:
			write("event: reconnect\ndata: {}\n\n")
			return
		case <-sub.Done:
			switch sub.Reason {
			case "deleted":
				write("event: room-deleted\ndata: {}\n\n")
			case "shutdown":
				// Spread the reconnect storm after a deploy.
				write("retry: %d\nevent: reconnect\ndata: {}\n\n", 500+rand.IntN(3000))
			case "kicked":
				// One last read delivers the banned event before the stream ends.
				if batch, err := h.app.Rooms.Next(ctx, reader); err == nil {
					for _, ev := range batch {
						raw, _ := json.Marshal(ev)
						write("id: %d\ndata: %s\n\n", ev.Seq, raw)
					}
				}
			}
			return
		}
	}
}
