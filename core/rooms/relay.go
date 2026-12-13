package rooms

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	nethttp "net/http"
	"slices"
	"time"

	"core/api/gen"
	"core/auth"
	"core/db/gen/extrovert/model"
	. "core/db/gen/extrovert/table"

	"github.com/go-jet/jet/v2/qrm"
	. "github.com/go-jet/jet/v2/sqlite"
	"golang.org/x/time/rate"
)

// requireMember returns the caller's member row, or not_member / banned.
func requireMember(ctx context.Context, q qrm.Queryable, key, id string) (model.Rooms, *model.Members, error) {
	room, err := getRoom(ctx, q, key)
	if err != nil {
		return room, nil, err
	}
	row, err := getMember(ctx, q, key, id)
	if err != nil {
		return room, nil, err
	}
	if row != nil && row.Status == statusBanned {
		return room, nil, errBanned
	}
	if row == nil || row.Status != statusMember {
		return room, nil, errNotMember
	}
	return room, row, nil
}

// Offer relays a signed key-exchange offer. Signatures are checked by the receiver (the
// server is untrusted); the server only enforces membership and epoch monotonicity.
func (s *Service) Offer(ctx context.Context, caller auth.Machine, key string, req gen.KeyOfferRequest) (gen.SeqResponse, error) {
	offer := req.Offer
	if offer.From != caller.ID {
		return gen.SeqResponse{}, invalid("/offer/from")
	}
	if offer.To == caller.ID {
		return gen.SeqResponse{}, invalid("/offer/to")
	}
	var seq int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, _, err := requireMember(ctx, tx, key, caller.ID); err != nil {
			return err
		}
		if to, err := getMember(ctx, tx, key, offer.To); err != nil {
			return err
		} else if to == nil || to.Status != statusMember {
			return invalid("/offer/to")
		}
		var epochs []model.KxEpochs
		err := SELECT(KxEpochs.AllColumns).FROM(KxEpochs).WHERE(KxEpochs.RoomKey.EQ(String(key)).AND(
			KxEpochs.FromID.EQ(String(caller.ID)).AND(KxEpochs.ToID.EQ(String(offer.To))).
				OR(KxEpochs.FromID.EQ(String(offer.To)).AND(KxEpochs.ToID.EQ(String(caller.ID)))))).
			QueryContext(ctx, tx, &epochs)
		if err != nil && !errors.Is(err, qrm.ErrNoRows) {
			return err
		}
		var mine, highest int64
		for _, e := range epochs {
			highest = max(highest, e.Epoch)
			if e.FromID == caller.ID {
				mine = e.Epoch
			}
		}
		// A sender never rewinds its own epoch or falls behind the pair, and starts each epoch
		// once. A resp answers at the init's epoch, which may be one the sender also started.
		e := int64(offer.Epoch)
		if e < mine || e < highest || (e == mine && offer.Kind == gen.KxOfferKindInit) {
			h := highest
			return &Error{Status: nethttp.StatusConflict, Code: "stale_epoch", HighestEpoch: &h}
		}
		if _, err := KxEpochs.INSERT(KxEpochs.AllColumns).
			MODEL(model.KxEpochs{RoomKey: key, FromID: caller.ID, ToID: offer.To, Epoch: int64(offer.Epoch)}).
			ON_CONFLICT(KxEpochs.RoomKey, KxEpochs.FromID, KxEpochs.ToID).DO_UPDATE(SET(KxEpochs.Epoch.SET(KxEpochs.EXCLUDED.Epoch))).
			ExecContext(ctx, tx); err != nil {
			return err
		}
		seq, err = s.appendEvent(ctx, tx, key, "kx-offer", []string{offer.To}, gen.KxOfferEvent{Offer: offer})
		return err
	})
	if err != nil {
		return gen.SeqResponse{}, err
	}
	s.hub.Notify(key)
	return gen.SeqResponse{Ok: true, Seq: int(seq)}, nil
}

// storedMessage keeps every recipient's envelope; each reader is shown only its own.
type storedMessage struct {
	Bid       string                     `json:"bid"`
	From      string                     `json:"from"`
	To        []string                   `json:"to,omitempty"`
	Envelopes map[string]gen.MsgEnvelope `json:"envelopes"`
}

func (s *Service) limiter(key, machine string) *rate.Limiter {
	s.pacingMu.Lock()
	defer s.pacingMu.Unlock()
	id := key + "\x00" + machine
	l, ok := s.pacing[id]
	if !ok {
		l = rate.NewLimiter(rate.Every(MessageEvery), MessageBurst)
		s.pacing[id] = l
	}
	return l
}

// Send relays one message's ciphertexts. Pacing (burst 3, then 1 per 5 s per member) is
// the back-pressure the CLI turns into <slow-down>.
func (s *Service) Send(ctx context.Context, caller auth.Machine, key string, req gen.MessageSendRequest) (gen.SeqResponse, error) {
	var seq int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		room, _, err := requireMember(ctx, tx, key, caller.ID)
		if err != nil {
			return err
		}
		if room.StoredBytes >= MaxStoredBytes {
			return errRoomFull
		}
		members, err := listMembers(ctx, tx, key, statusMember)
		if err != nil {
			return err
		}
		isMember := func(id string) bool {
			return slices.ContainsFunc(members, func(m model.Members) bool { return m.MachineID == id })
		}
		msg := storedMessage{Bid: req.Bid, From: caller.ID, To: req.To, Envelopes: map[string]gen.MsgEnvelope{}}
		recipients := make([]string, 0, len(req.Envelopes))
		for i, env := range req.Envelopes {
			if env.From != caller.ID {
				return invalid("/envelopes/" + itoa(i) + "/from")
			}
			if env.To == caller.ID || !isMember(env.To) {
				return invalid("/envelopes/" + itoa(i) + "/to")
			}
			if _, dup := msg.Envelopes[env.To]; dup {
				return invalid("/envelopes/" + itoa(i) + "/to")
			}
			msg.Envelopes[env.To] = env
			recipients = append(recipients, env.To)
		}
		if req.To != nil {
			want := slices.Clone(req.To)
			got := slices.Clone(recipients)
			slices.Sort(want)
			slices.Sort(got)
			if !slices.Equal(want, got) {
				return invalid("/to")
			}
		}
		// Pace only requests that would otherwise succeed.
		r := s.limiter(key, caller.ID).ReserveN(s.now(), 1)
		if delay := r.DelayFrom(s.now()); delay > 0 {
			r.CancelAt(s.now())
			return &Error{Status: nethttp.StatusTooManyRequests, Code: "slow_down", RetryAfterMs: delay.Milliseconds() + 1}
		}
		seq, err = s.appendEvent(ctx, tx, key, "message", recipients, msg)
		return err
	})
	if err != nil {
		return gen.SeqResponse{}, err
	}
	s.hub.Notify(key)
	return gen.SeqResponse{Ok: true, Seq: int(seq)}, nil
}

func itoa(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}

// ---- reading the log ----

// Reader is one subscriber's view of the room log.
type Reader struct {
	Key, Machine string
	Member       bool
	Floor        int64 // seq > Floor only
}

// OpenReader checks the caller may stream this room. Members see the room from their
// joined_seq; pending and waiting requesters see only events addressed to them.
func (s *Service) OpenReader(ctx context.Context, caller auth.Machine, key string, after int64) (*Reader, error) {
	if _, err := getRoom(ctx, s.db, key); err != nil {
		return nil, err
	}
	row, err := getMember(ctx, s.db, key, caller.ID)
	if err != nil {
		return nil, err
	}
	switch {
	case row == nil || row.Status == statusAllowed:
		return nil, errNotMember
	case row.Status == statusBanned:
		return nil, errBanned
	}
	reader := &Reader{Key: key, Machine: caller.ID, Member: row.Status == statusMember, Floor: after}
	if reader.Member && row.JoinedSeq != nil && *row.JoinedSeq > after {
		reader.Floor = *row.JoinedSeq
	}
	if _, err := Rooms.UPDATE(Rooms.LastActivityAt).SET(s.now().UTC()).WHERE(Rooms.Key.EQ(String(key))).ExecContext(ctx, s.db); err != nil {
		return nil, err
	}
	return reader, nil
}

// Next returns the reader's visible events after its floor and advances the floor. It
// re-reads the caller's status each time, so a ban or acceptance applies immediately.
func (s *Service) Next(ctx context.Context, reader *Reader) ([]gen.EventEnvelope, error) {
	row, err := getMember(ctx, s.db, reader.Key, reader.Machine)
	if err != nil {
		return nil, err
	}
	if row == nil {
		if _, err := getRoom(ctx, s.db, reader.Key); err != nil {
			return nil, err
		}
		return nil, errNotMember
	}
	// Accepted while streaming: the floor is still below the acceptance, so the room's
	// events from joined_seq on become visible on this same read.
	reader.Member = row.Status == statusMember

	var rows []model.Events
	err = SELECT(Events.AllColumns).FROM(Events).
		WHERE(Events.RoomKey.EQ(String(reader.Key)).AND(Events.Seq.GT(Int(reader.Floor)))).
		ORDER_BY(Events.Seq.ASC()).LIMIT(streamBatch).QueryContext(ctx, s.db, &rows)
	if err != nil && !errors.Is(err, qrm.ErrNoRows) {
		return nil, err
	}
	out := make([]gen.EventEnvelope, 0, len(rows))
	for _, ev := range rows {
		reader.Floor = ev.Seq
		data, visible, err := project(ev, reader, row)
		if err != nil {
			return nil, err
		}
		if visible {
			out = append(out, gen.EventEnvelope{Seq: int(ev.Seq), At: ev.CreatedAt.UTC(), Type: gen.EventEnvelopeType(ev.Type), Data: data})
		}
	}
	if row.Status == statusBanned && len(out) == 0 {
		return nil, errBanned
	}
	return out, nil
}

func project(ev model.Events, reader *Reader, row *model.Members) (map[string]any, bool, error) {
	if ev.Audience == nil {
		if !reader.Member || row.JoinedSeq == nil || ev.Seq <= *row.JoinedSeq {
			return nil, false, nil
		}
	} else {
		var audience []string
		if err := json.Unmarshal([]byte(*ev.Audience), &audience); err != nil {
			return nil, false, err
		}
		if !slices.Contains(audience, reader.Machine) {
			return nil, false, nil
		}
	}
	if ev.Type == "message" {
		var msg storedMessage
		if err := json.Unmarshal([]byte(ev.Payload), &msg); err != nil {
			return nil, false, err
		}
		env, ok := msg.Envelopes[reader.Machine]
		if !ok {
			return nil, false, nil
		}
		data := map[string]any{"bid": msg.Bid, "from": msg.From, "envelope": env}
		if msg.To != nil {
			data["to"] = msg.To
		}
		return data, true, nil
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(ev.Payload), &data); err != nil {
		return nil, false, err
	}
	return data, true, nil
}

// Janitor deletes rooms idle past ttl that nobody is connected to.
func (s *Service) Janitor(ctx context.Context, ttl time.Duration) (int, error) {
	var idle []model.Rooms
	cutoff := s.now().UTC().Add(-ttl)
	err := SELECT(Rooms.Key).FROM(Rooms).
		WHERE(Rooms.LastActivityAt.LT(DateTime(cutoff.Year(), cutoff.Month(), cutoff.Day(), cutoff.Hour(), cutoff.Minute(), cutoff.Second()))).
		QueryContext(ctx, s.db, &idle)
	if err != nil && !errors.Is(err, qrm.ErrNoRows) {
		return 0, err
	}
	deleted := 0
	for _, room := range idle {
		if s.hub.HasLive(room.Key) {
			continue
		}
		if err := s.inTx(ctx, func(tx *sql.Tx) error { return s.deleteRoom(ctx, tx, room.Key) }); err != nil {
			return deleted, err
		}
		deleted++
	}
	return deleted, nil
}
