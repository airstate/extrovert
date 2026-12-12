package rooms

import "time"

// Tunables. Message pacing is the user-facing back-pressure: a burst of 3, then one per 5 s.
const (
	MessageBurst        = 3
	MessageEvery        = 5 * time.Second
	MaxRoomsPerOwner    = 50
	MaxPendingPerRoom   = 10
	MaxStoredBytes      = 50 << 20
	MaxParticipantsCap  = 16
	DefaultParticipants = 2
	streamBatch         = 200
)
