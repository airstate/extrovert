package rooms

import nethttp "net/http"

// Error is a client-facing failure with a stable code (the {ok:false,error:{code}} envelope).
type Error struct {
	Status       int
	Code         string
	Pointer      string
	RetryAfterMs int64
	HighestEpoch *int64
}

func (e *Error) Error() string { return e.Code }

func fail(status int, code string) *Error { return &Error{Status: status, Code: code} }

var (
	errNotFound      = fail(nethttp.StatusNotFound, "not_found")
	errNotMember     = fail(nethttp.StatusForbidden, "not_member")
	errNotOwner      = fail(nethttp.StatusForbidden, "not_owner")
	errBanned        = fail(nethttp.StatusForbidden, "banned")
	errAtCapacity    = fail(nethttp.StatusConflict, "at_capacity")
	errKeyTaken      = fail(nethttp.StatusConflict, "room_key_taken")
	errRoomFull      = fail(nethttp.StatusRequestEntityTooLarge, "room_full")
	errTooManyRooms  = fail(nethttp.StatusTooManyRequests, "rate_limited")
	errTooManyQueued = fail(nethttp.StatusTooManyRequests, "rate_limited")
)

func invalid(pointer string) *Error {
	return &Error{Status: nethttp.StatusBadRequest, Code: "invalid_request", Pointer: pointer}
}
