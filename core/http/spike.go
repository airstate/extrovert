package http

import (
	"fmt"
	nethttp "net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

// Phase 0 spike S1: does Railway's edge stream SSE unbuffered, and how long does it hold
// a stream? Events are synthetic: id n is the n-th 30 s slot since the epoch, so a
// reconnect with Last-Event-ID replays the slots it missed and gaps are visible.
const spikeSlot = 30 * time.Second

func spikeSSE(c *gin.Context) {
	h := c.Writer.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("X-Accel-Buffering", "no")
	h.Set("Connection", "keep-alive")
	c.Status(nethttp.StatusOK)

	write := func(format string, args ...any) bool {
		if _, err := fmt.Fprintf(c.Writer, format, args...); err != nil {
			return false
		}
		c.Writer.Flush()
		return true
	}

	opened := time.Now()
	slot := func(t time.Time) int64 { return t.UnixNano() / int64(spikeSlot) }
	last := slot(opened)
	if raw := c.GetHeader("Last-Event-ID"); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n < last {
			last = n
		}
	}

	if !write(": open proto=%s xff=%q xrealip=%q remote=%q\n\n", c.Request.Proto,
		c.GetHeader("X-Forwarded-For"), c.GetHeader("X-Real-IP"), c.Request.RemoteAddr) {
		return
	}

	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-ping.C:
			if !write(": ping %d\n\n", time.Now().UnixMilli()) {
				return
			}
		case now := <-tick.C:
			for cur := slot(now); last < cur; {
				last++
				sent := time.Unix(0, last*int64(spikeSlot))
				if !write("id: %d\nevent: tick\ndata: {\"id\":%d,\"slotAt\":%d,\"sentAt\":%d,\"streamAgeMs\":%d}\n\n",
					last, last, sent.UnixMilli(), now.UnixMilli(), now.Sub(opened).Milliseconds()) {
					return
				}
			}
		}
	}
}
