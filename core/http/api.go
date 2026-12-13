package http

import (
	"encoding/json"
	"errors"
	"io"
	nethttp "net/http"
	"strconv"
	"time"

	"core/api"
	"core/api/gen"
	"core/auth"
	"core/ratelimit"
	"core/rooms"
	"core/services"

	"github.com/gin-gonic/gin"
)

type handlers struct {
	app    *services.Services
	limits *ratelimit.Limits
	sse    *sseLimits
}

func registerAPI(engine *gin.Engine, app *services.Services) {
	h := &handlers{app: app, limits: ratelimit.New(), sse: newSSELimits()}
	v1 := engine.Group("/api/v1")

	// Public: what the room page shows.
	v1.GET("/rooms/:key/status", h.status)

	v1.POST("/identities", h.limit("identity", time.Hour/30, 30), app.Verifier.Register())
	signed := v1.Group("", app.Verifier.Middleware())
	signed.POST("/rooms", h.limit("create", time.Hour/20, 20), h.create)
	signed.POST("/rooms/:key/join", h.limit("join", time.Hour/30, 30), h.join)
	signed.GET("/rooms/:key/events", h.events)
	signed.POST("/rooms/:key/key-offers", h.limit("offer", time.Minute/60, 60), h.offer)
	signed.POST("/rooms/:key/messages", h.message)
	signed.POST("/rooms/:key/open", h.open)
	signed.POST("/rooms/:key/close", h.closeRoom)
	signed.POST("/rooms/:key/allow", h.allow)
	signed.POST("/rooms/:key/ban", h.ban)
	signed.DELETE("/rooms/:key", h.deleteRoom)
	signed.GET("/rooms/:key/peers", h.peers)
}

// clientIP is Railway's X-Real-IP when present; elsewhere (local dev, tests) the socket peer.
func clientIP(c *gin.Context) string {
	if ip := c.GetHeader("X-Real-IP"); ip != "" {
		return ip
	}
	return c.RemoteIP()
}

// limit applies the same bucket per IP and per machine: machine ids are free to mint, so
// the IP bucket is the real defense and the machine bucket stops one noisy client early.
func (h *handlers) limit(bucket string, every time.Duration, burst int) gin.HandlerFunc {
	return func(c *gin.Context) {
		keys := []string{"ip:" + clientIP(c)}
		if m, ok := auth.Lookup(c); ok {
			keys = append(keys, "m:"+m.ID)
		}
		for _, key := range keys {
			if ok, wait := h.limits.Allow(bucket, key, every, burst); !ok {
				writeError(c, &rooms.Error{Status: nethttp.StatusTooManyRequests, Code: "rate_limited", RetryAfterMs: wait.Milliseconds() + 1})
				c.Abort()
				return
			}
		}
		c.Next()
	}
}

// bind validates the body against its schema, then decodes it.
func bind[T any](c *gin.Context, app *services.Services, schema string) (T, bool) {
	var out T
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeError(c, &rooms.Error{Status: nethttp.StatusBadRequest, Code: "invalid_request"})
		return out, false
	}
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	problems, err := app.Validator.Validate(schema, raw)
	if err != nil {
		internalError(c, err)
		return out, false
	}
	if len(problems) > 0 {
		writeError(c, &rooms.Error{Status: nethttp.StatusBadRequest, Code: "invalid_request", Pointer: problems[0].Pointer})
		return out, false
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		writeError(c, &rooms.Error{Status: nethttp.StatusBadRequest, Code: "invalid_request"})
		return out, false
	}
	return out, true
}

// respond checks the outgoing body against its schema too: the contract binds both ways.
func respond(c *gin.Context, app *services.Services, status int, schema string, body any, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	raw, err := json.Marshal(body)
	if err != nil {
		internalError(c, err)
		return
	}
	if problems, verr := app.Validator.Validate(schema, raw); verr != nil || len(problems) > 0 {
		internalError(c, errors.Join(verr, errors.New("response violates "+schema+" at "+firstPointer(problems))))
		return
	}
	c.Data(status, "application/json; charset=utf-8", raw)
}

func firstPointer(problems []api.Problem) string {
	if len(problems) == 0 {
		return ""
	}
	return problems[0].Pointer + " (" + problems[0].Keyword + ")"
}

func writeError(c *gin.Context, err error) {
	var re *rooms.Error
	if !errors.As(err, &re) {
		internalError(c, err)
		return
	}
	body := gen.ErrorResponseError{Code: gen.ErrorResponseErrorCode(re.Code)}
	if re.Pointer != "" {
		body.Pointer = &re.Pointer
	}
	if re.RetryAfterMs > 0 {
		ms := int(re.RetryAfterMs)
		body.RetryAfterMs = &ms
		c.Header("Retry-After", strconv.FormatInt((re.RetryAfterMs+999)/1000, 10))
	}
	if re.HighestEpoch != nil {
		h := int(*re.HighestEpoch)
		body.HighestEpoch = &h
	}
	c.JSON(re.Status, gen.ErrorResponse{Ok: false, Error: body})
}

func (h *handlers) create(c *gin.Context) {
	req, ok := bind[gen.RoomCreateRequest](c, h.app, "api/room-create.req.json")
	if !ok {
		return
	}
	res, err := h.app.Rooms.Create(c.Request.Context(), auth.From(c), req)
	respond(c, h.app, nethttp.StatusCreated, "api/room-create.res.json", res, err)
}

func (h *handlers) join(c *gin.Context) {
	req, ok := bind[gen.JoinRequest](c, h.app, "api/join.req.json")
	if !ok {
		return
	}
	res, err := h.app.Rooms.Join(c.Request.Context(), auth.From(c), c.Param("key"), req)
	respond(c, h.app, nethttp.StatusOK, "api/join.res.json", res, err)
}

func (h *handlers) offer(c *gin.Context) {
	req, ok := bind[gen.KeyOfferRequest](c, h.app, "api/key-offer.req.json")
	if !ok {
		return
	}
	res, err := h.app.Rooms.Offer(c.Request.Context(), auth.From(c), c.Param("key"), req)
	respond(c, h.app, nethttp.StatusOK, "api/seq.res.json", res, err)
}

func (h *handlers) message(c *gin.Context) {
	req, ok := bind[gen.MessageSendRequest](c, h.app, "api/message-send.req.json")
	if !ok {
		return
	}
	res, err := h.app.Rooms.Send(c.Request.Context(), auth.From(c), c.Param("key"), req)
	respond(c, h.app, nethttp.StatusOK, "api/seq.res.json", res, err)
}

func (h *handlers) open(c *gin.Context) {
	req, ok := bind[gen.OpenRequest](c, h.app, "api/open.req.json")
	if !ok {
		return
	}
	res, err := h.app.Rooms.Open(c.Request.Context(), auth.From(c), c.Param("key"), req)
	respond(c, h.app, nethttp.StatusOK, "api/room.res.json", res, err)
}

func (h *handlers) closeRoom(c *gin.Context) {
	res, err := h.app.Rooms.Close(c.Request.Context(), auth.From(c), c.Param("key"))
	respond(c, h.app, nethttp.StatusOK, "api/room.res.json", res, err)
}

func (h *handlers) allow(c *gin.Context) {
	req, ok := bind[gen.PeerRefRequest](c, h.app, "api/peer-ref.req.json")
	if !ok {
		return
	}
	res, err := h.app.Rooms.Allow(c.Request.Context(), auth.From(c), c.Param("key"), req)
	respond(c, h.app, nethttp.StatusOK, "api/room.res.json", res, err)
}

func (h *handlers) ban(c *gin.Context) {
	req, ok := bind[gen.PeerRefRequest](c, h.app, "api/peer-ref.req.json")
	if !ok {
		return
	}
	res, err := h.app.Rooms.Ban(c.Request.Context(), auth.From(c), c.Param("key"), req)
	respond(c, h.app, nethttp.StatusOK, "api/room.res.json", res, err)
}

func (h *handlers) deleteRoom(c *gin.Context) {
	err := h.app.Rooms.Delete(c.Request.Context(), auth.From(c), c.Param("key"))
	respond(c, h.app, nethttp.StatusOK, "api/ok.res.json", gen.OkResponse{Ok: true}, err)
}

func (h *handlers) peers(c *gin.Context) {
	res, err := h.app.Rooms.Peers(c.Request.Context(), auth.From(c), c.Param("key"))
	respond(c, h.app, nethttp.StatusOK, "api/peers.res.json", res, err)
}

func (h *handlers) status(c *gin.Context) {
	if ok, wait := h.limits.Allow("status", "ip:"+clientIP(c), time.Second, 20); !ok {
		writeError(c, &rooms.Error{Status: nethttp.StatusTooManyRequests, Code: "rate_limited", RetryAfterMs: wait.Milliseconds() + 1})
		return
	}
	res, err := h.app.Rooms.Status(c.Request.Context(), c.Param("key"))
	respond(c, h.app, nethttp.StatusOK, "api/status.res.json", res, err)
}
