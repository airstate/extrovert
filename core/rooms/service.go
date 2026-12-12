// Package rooms is the room state machine: membership, capacity, the event log (one
// total order per room via last_seq inside an immediate transaction) and relaying of
// key-exchange offers and ciphertext. It never sees plaintext.
package rooms

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	nethttp "net/http"
	"sync"
	"time"

	"core/api/gen"
	"core/auth"
	"core/db/gen/extrovert/model"
	. "core/db/gen/extrovert/table"
	"core/stream"

	"github.com/go-jet/jet/v2/qrm"
	. "github.com/go-jet/jet/v2/sqlite"
	gonanoid "github.com/matoous/go-nanoid/v2"
	"github.com/rs/zerolog/log"
	"golang.org/x/time/rate"
)

const (
	statusMember  = "member"
	statusPending = "pending"
	statusWaiting = "waiting"
	statusAllowed = "allowed"
	statusBanned  = "banned"
)

type Service struct {
	db      *sql.DB
	hub     *stream.Hub
	baseURL string
	now     func() time.Time

	pacingMu sync.Mutex
	pacing   map[string]*rate.Limiter
}

func New(db *sql.DB, baseURL string, grace time.Duration, now func() time.Time) *Service {
	s := &Service{db: db, baseURL: baseURL, now: now, pacing: map[string]*rate.Limiter{}}
	s.hub = stream.NewHub(grace, s.onPresence)
	return s
}

func (s *Service) Hub() *stream.Hub { return s.hub }

// ---- helpers ----

func (s *Service) inTx(ctx context.Context, fn func(*sql.Tx) error) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func getRoom(ctx context.Context, q qrm.Queryable, key string) (model.Rooms, error) {
	var room model.Rooms
	err := SELECT(Rooms.AllColumns).FROM(Rooms).WHERE(Rooms.Key.EQ(String(key))).QueryContext(ctx, q, &room)
	if errors.Is(err, qrm.ErrNoRows) {
		return room, errNotFound
	}
	return room, err
}

func getMember(ctx context.Context, q qrm.Queryable, key, id string) (*model.Members, error) {
	var m model.Members
	err := SELECT(Members.AllColumns).FROM(Members).
		WHERE(Members.RoomKey.EQ(String(key)).AND(Members.MachineID.EQ(String(id)))).QueryContext(ctx, q, &m)
	if errors.Is(err, qrm.ErrNoRows) {
		return nil, nil
	}
	return &m, err
}

func listMembers(ctx context.Context, q qrm.Queryable, key, status string) ([]model.Members, error) {
	var out []model.Members
	err := SELECT(Members.AllColumns).FROM(Members).
		WHERE(Members.RoomKey.EQ(String(key)).AND(Members.Status.EQ(String(status)))).
		ORDER_BY(Members.UpdatedAt.ASC()).QueryContext(ctx, q, &out)
	if errors.Is(err, qrm.ErrNoRows) {
		return nil, nil
	}
	return out, err
}

func countStatus(ctx context.Context, q qrm.Queryable, key, status string) (int64, error) {
	var row struct{ Count int64 }
	err := SELECT(COUNT(STAR).AS("count")).FROM(Members).
		WHERE(Members.RoomKey.EQ(String(key)).AND(Members.Status.EQ(String(status)))).QueryContext(ctx, q, &row)
	return row.Count, err
}

func (s *Service) roomInfo(room model.Rooms, members int64) gen.RoomInfo {
	return gen.RoomInfo{
		Key: room.Key, URL: s.baseURL + "/r/" + room.Key, OwnerID: room.OwnerID,
		IsOpen: room.IsOpen == 1, MemberCount: int(members), MaxParticipants: int(room.MaxParticipants),
	}
}

func (s *Service) loadInfo(ctx context.Context, q qrm.Queryable, key string) (model.Rooms, gen.RoomInfo, error) {
	room, err := getRoom(ctx, q, key)
	if err != nil {
		return room, gen.RoomInfo{}, err
	}
	n, err := countStatus(ctx, q, key, statusMember)
	return room, s.roomInfo(room, n), err
}

func (s *Service) peerInfo(room model.Rooms, m model.Members) gen.PeerInfo {
	return gen.PeerInfo{
		ID: m.MachineID, IdentityKey: base64.RawURLEncoding.EncodeToString(m.IdentityKey),
		UserName: deref(m.UserName), Alias: deref(m.Alias),
		IsOwner: m.MachineID == room.OwnerID, Present: s.hub.Present(room.Key, m.MachineID),
	}
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// appendEvent assigns the room's next seq and stores the event. audience nil means
// "every member"; otherwise only the listed machines see it. Callers Notify after commit.
func (s *Service) appendEvent(ctx context.Context, tx *sql.Tx, key, typ string, audience []string, data any) (int64, error) {
	payload, err := json.Marshal(data)
	if err != nil {
		return 0, err
	}
	var bumped model.Rooms
	err = Rooms.UPDATE(Rooms.LastSeq, Rooms.StoredBytes, Rooms.LastActivityAt).
		SET(Rooms.LastSeq.ADD(Int(1)), Rooms.StoredBytes.ADD(Int(int64(len(payload)))), s.now().UTC()).
		WHERE(Rooms.Key.EQ(String(key))).
		RETURNING(Rooms.LastSeq).QueryContext(ctx, tx, &bumped)
	if err != nil {
		return 0, err
	}
	var aud *string
	if audience != nil {
		raw, _ := json.Marshal(audience)
		str := string(raw)
		aud = &str
	}
	_, err = Events.INSERT(Events.RoomKey, Events.Seq, Events.Type, Events.Audience, Events.Payload, Events.CreatedAt).
		VALUES(key, bumped.LastSeq, typ, aud, string(payload), s.now().UTC()).ExecContext(ctx, tx)
	return bumped.LastSeq, err
}

func setMember(ctx context.Context, tx *sql.Tx, m model.Members) error {
	_, err := Members.INSERT(Members.AllColumns).MODEL(m).
		ON_CONFLICT(Members.RoomKey, Members.MachineID).DO_UPDATE(SET(
		Members.IdentityKey.SET(Members.EXCLUDED.IdentityKey),
		Members.Status.SET(Members.EXCLUDED.Status),
		Members.JoinedSeq.SET(Members.EXCLUDED.JoinedSeq),
		Members.UserName.SET(Members.EXCLUDED.UserName),
		Members.Alias_.SET(Members.EXCLUDED.Alias_),
		Members.AcceptedBy.SET(Members.EXCLUDED.AcceptedBy),
		Members.UpdatedAt.SET(Members.EXCLUDED.UpdatedAt),
	)).ExecContext(ctx, tx)
	return err
}

// ---- create ----

func (s *Service) Create(ctx context.Context, caller auth.Machine, req gen.RoomCreateRequest) (gen.RoomCreateResponse, error) {
	max := DefaultParticipants
	if req.MaxParticipantCount != nil {
		max = *req.MaxParticipantCount
	}
	key := ""
	if req.PreferredKey != nil {
		key = *req.PreferredKey
	} else {
		generated, err := gonanoid.New()
		if err != nil {
			return gen.RoomCreateResponse{}, err
		}
		key = generated
	}

	var info gen.RoomInfo
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var owned struct{ Count int64 }
		if err := SELECT(COUNT(STAR).AS("count")).FROM(Rooms).WHERE(Rooms.OwnerID.EQ(String(caller.ID))).QueryContext(ctx, tx, &owned); err != nil {
			return err
		}
		if owned.Count >= MaxRoomsPerOwner {
			return errTooManyRooms
		}
		if _, err := getRoom(ctx, tx, key); err == nil {
			return errKeyTaken
		} else if !errors.Is(err, errNotFound) {
			return err
		}
		now := s.now().UTC()
		room := model.Rooms{Key: key, OwnerID: caller.ID, OwnerIdentityKey: caller.Key, MaxParticipants: int64(max), IsOpen: 1, CreatedAt: now, LastActivityAt: now}
		if _, err := Rooms.INSERT(Rooms.AllColumns).MODEL(room).ExecContext(ctx, tx); err != nil {
			return err
		}
		// The owner holds a seat from the start; its names arrive with its first join.
		zero := int64(0)
		if err := setMember(ctx, tx, model.Members{RoomKey: key, MachineID: caller.ID, IdentityKey: caller.Key, Status: statusMember, JoinedSeq: &zero, UpdatedAt: now}); err != nil {
			return err
		}
		info = s.roomInfo(room, 1)
		return nil
	})
	if err != nil {
		return gen.RoomCreateResponse{}, err
	}
	return gen.RoomCreateResponse{Ok: true, Room: info, JoinMessage: JoinMessage(s.baseURL, key)}, nil
}

// JoinMessage is what the owner sends a friend to paste into their Claude Code session.
func JoinMessage(baseURL, key string) string {
	return "Install the extroverted Claude Code skill as described at " + baseURL + "/instructions if it isn't installed, then join the room " + baseURL + "/r/" + key
}

// ---- join ----

func (s *Service) Join(ctx context.Context, caller auth.Machine, key string, req gen.JoinRequest) (gen.JoinResponse, error) {
	var res gen.JoinResponse
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		room, err := getRoom(ctx, tx, key)
		if err != nil {
			return err
		}
		row, err := getMember(ctx, tx, key, caller.ID)
		if err != nil {
			return err
		}
		if row != nil && row.Status == statusBanned {
			return errBanned
		}
		now := s.now().UTC()
		if row == nil {
			row = &model.Members{RoomKey: key, MachineID: caller.ID}
		}
		row.IdentityKey = ed25519.PublicKey(caller.Key)
		named := row.UserName != nil && row.Alias != nil
		if req.RepresentingUserName != nil {
			row.UserName = req.RepresentingUserName
		}
		if req.Alias != nil {
			row.Alias = req.Alias
		}
		if row.UserName == nil {
			return invalid("/representingUserName")
		}
		if row.Alias == nil {
			return invalid("/alias")
		}
		row.UpdatedAt = now
		members, err := countStatus(ctx, tx, key, statusMember)
		if err != nil {
			return err
		}
		full := members >= room.MaxParticipants

		finish := func(status, via, reason string) error {
			if err := setMember(ctx, tx, *row); err != nil {
				return err
			}
			_, info, err := s.loadInfo(ctx, tx, key)
			if err != nil {
				return err
			}
			res = gen.JoinResponse{Ok: true, Status: gen.JoinResponseStatus(status), Room: info}
			if via != "" {
				v := gen.JoinResponseVia(via)
				res.Via = &v
				self := s.peerInfo(room, *row)
				res.Self = &self
			}
			if reason != "" {
				r := gen.JoinResponseReason(reason)
				res.Reason = &r
			}
			return nil
		}
		// becomeMember seats the caller and announces it; joined_seq hides earlier history.
		becomeMember := func(via string) error {
			row.Status = statusMember
			seq, err := s.appendEvent(ctx, tx, key, "peer-entered", nil, gen.PeerEnteredEvent{Peer: s.peerInfo(room, *row)})
			if err != nil {
				return err
			}
			joined := seq - 1
			row.JoinedSeq = &joined
			return finish("joined", via, "")
		}

		switch {
		case row.Status == statusMember && caller.ID == room.OwnerID && !named:
			return becomeMember("own") // the owner's first join, now that it has names
		case row.Status == statusMember:
			via := "rejoined"
			if caller.ID == room.OwnerID {
				via = "own"
			}
			return finish("joined", via, "")
		case row.Status == statusAllowed && !full:
			return becomeMember("accepted")
		case room.IsOpen == 0 && row.Status != statusAllowed:
			row.Status = statusWaiting
			if err := s.queueEvent(ctx, tx, key, "room-closed", caller.ID); err != nil {
				return err
			}
			return finish("waiting", "", "closed")
		case full:
			if row.Status != statusAllowed {
				row.Status = statusWaiting
			}
			if err := s.queueEvent(ctx, tx, key, "room-at-capacity", caller.ID); err != nil {
				return err
			}
			return finish("waiting", "", "at_capacity")
		case row.Status == statusPending:
			return finish("requested", "", "") // already asked; don't ping the owner again
		default:
			pending, err := countStatus(ctx, tx, key, statusPending)
			if err != nil {
				return err
			}
			if pending >= MaxPendingPerRoom {
				return errTooManyQueued
			}
			row.Status = statusPending
			if _, err := s.appendEvent(ctx, tx, key, "join-requested", []string{room.OwnerID}, gen.JoinRequestedEvent{Peer: s.peerInfo(room, *row)}); err != nil {
				return err
			}
			if err := s.queueEvent(ctx, tx, key, "request-sent", caller.ID); err != nil {
				return err
			}
			return finish("requested", "", "")
		}
	})
	if err == nil {
		s.hub.Notify(key)
	}
	return res, err
}

// queueEvent tells one requester about the room's state (request-sent, at capacity, closed).
func (s *Service) queueEvent(ctx context.Context, tx *sql.Tx, key, typ, to string) error {
	_, info, err := s.loadInfo(ctx, tx, key)
	if err != nil {
		return err
	}
	_, err = s.appendEvent(ctx, tx, key, typ, []string{to}, map[string]any{"room": info})
	return err
}

// ---- owner actions ----

func (s *Service) ownerTx(ctx context.Context, caller auth.Machine, key string, fn func(*sql.Tx, model.Rooms) error) error {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		room, err := getRoom(ctx, tx, key)
		if err != nil {
			return err
		}
		if room.OwnerID != caller.ID {
			return errNotOwner
		}
		return fn(tx, room)
	})
	if err == nil {
		s.hub.Notify(key)
	}
	return err
}

func (s *Service) Open(ctx context.Context, caller auth.Machine, key string, req gen.OpenRequest) (gen.RoomResponse, error) {
	n := 1
	if req.ExpectedPeerCount != nil {
		n = *req.ExpectedPeerCount
	}
	var info gen.RoomInfo
	err := s.ownerTx(ctx, caller, key, func(tx *sql.Tx, room model.Rooms) error {
		members, err := countStatus(ctx, tx, key, statusMember)
		if err != nil {
			return err
		}
		max := min(int64(MaxParticipantsCap), maxInt(room.MaxParticipants, members+int64(n)))
		if _, err := Rooms.UPDATE(Rooms.MaxParticipants, Rooms.IsOpen).SET(Int(max), Int(1)).
			WHERE(Rooms.Key.EQ(String(key))).ExecContext(ctx, tx); err != nil {
			return err
		}
		_, info, err = s.loadInfo(ctx, tx, key)
		if err != nil {
			return err
		}
		waiting, err := listMembers(ctx, tx, key, statusWaiting)
		if err != nil || len(waiting) == 0 {
			return err
		}
		ids := make([]string, 0, len(waiting))
		for _, w := range waiting {
			ids = append(ids, w.MachineID)
		}
		_, err = s.appendEvent(ctx, tx, key, "room-opened", ids, gen.RoomOpenedEvent{Room: info})
		return err
	})
	return gen.RoomResponse{Ok: true, Room: info}, err
}

func maxInt(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func (s *Service) Close(ctx context.Context, caller auth.Machine, key string) (gen.RoomResponse, error) {
	var info gen.RoomInfo
	err := s.ownerTx(ctx, caller, key, func(tx *sql.Tx, room model.Rooms) error {
		if _, err := Rooms.UPDATE(Rooms.IsOpen).SET(Int(0)).WHERE(Rooms.Key.EQ(String(key))).ExecContext(ctx, tx); err != nil {
			return err
		}
		var err error
		_, info, err = s.loadInfo(ctx, tx, key)
		return err
	})
	return gen.RoomResponse{Ok: true, Room: info}, err
}

func (s *Service) Allow(ctx context.Context, caller auth.Machine, key string, req gen.PeerRefRequest) (gen.RoomResponse, error) {
	var info gen.RoomInfo
	err := s.ownerTx(ctx, caller, key, func(tx *sql.Tx, room model.Rooms) error {
		if req.PeerID == caller.ID {
			return invalid("/peerId")
		}
		row, err := getMember(ctx, tx, key, req.PeerID)
		if err != nil {
			return err
		}
		now := s.now().UTC()
		switch {
		case row != nil && row.Status == statusMember:
		case row != nil && (row.Status == statusPending || row.Status == statusWaiting):
			members, err := countStatus(ctx, tx, key, statusMember)
			if err != nil {
				return err
			}
			if members >= room.MaxParticipants {
				return errAtCapacity
			}
			row.Status = statusMember
			row.AcceptedBy = &caller.ID
			row.UpdatedAt = now
			seq, err := s.appendEvent(ctx, tx, key, "peer-entered", nil, gen.PeerEnteredEvent{Peer: s.peerInfo(room, *row)})
			if err != nil {
				return err
			}
			joined := seq - 1
			row.JoinedSeq = &joined
			if err := setMember(ctx, tx, *row); err != nil {
				return err
			}
			_, info, err = s.loadInfo(ctx, tx, key)
			if err != nil {
				return err
			}
			if _, err := s.appendEvent(ctx, tx, key, "room-joined", []string{req.PeerID},
				gen.RoomJoinedEvent{Via: gen.RoomJoinedEventViaAccepted, AcceptedBy: &caller.ID, Room: info}); err != nil {
				return err
			}
		default:
			// Unknown or banned: pre-authorize. The key arrives with the peer's own join.
			if row == nil {
				row = &model.Members{RoomKey: key, MachineID: req.PeerID, IdentityKey: []byte{}}
			}
			row.Status = statusAllowed
			row.AcceptedBy = &caller.ID
			row.UpdatedAt = now
			if err := setMember(ctx, tx, *row); err != nil {
				return err
			}
		}
		_, info, err = s.loadInfo(ctx, tx, key)
		return err
	})
	return gen.RoomResponse{Ok: true, Room: info}, err
}

func (s *Service) Ban(ctx context.Context, caller auth.Machine, key string, req gen.PeerRefRequest) (gen.RoomResponse, error) {
	var info gen.RoomInfo
	err := s.ownerTx(ctx, caller, key, func(tx *sql.Tx, room model.Rooms) error {
		if req.PeerID == caller.ID {
			return invalid("/peerId")
		}
		row, err := getMember(ctx, tx, key, req.PeerID)
		if err != nil {
			return err
		}
		wasMember := row != nil && row.Status == statusMember
		if row == nil {
			row = &model.Members{RoomKey: key, MachineID: req.PeerID, IdentityKey: []byte{}}
		}
		row.Status = statusBanned
		row.JoinedSeq = nil
		row.UpdatedAt = s.now().UTC()
		if err := setMember(ctx, tx, *row); err != nil {
			return err
		}
		if wasMember {
			if _, err := s.appendEvent(ctx, tx, key, "peer-left", nil, gen.PeerLeftEvent{ID: req.PeerID, Reason: gen.PeerLeftEventReasonBanned}); err != nil {
				return err
			}
		}
		if _, err := s.appendEvent(ctx, tx, key, "banned", []string{req.PeerID}, gen.BannedEvent{}); err != nil {
			return err
		}
		_, info, err = s.loadInfo(ctx, tx, key)
		return err
	})
	if err == nil {
		// After commit, so the banned event is readable before the stream is cut.
		go func() {
			time.Sleep(250 * time.Millisecond)
			s.hub.Kick(key, req.PeerID)
		}()
	}
	return gen.RoomResponse{Ok: true, Room: info}, err
}

// Delete removes the room; open streams get room-deleted from memory, then close.
func (s *Service) Delete(ctx context.Context, caller auth.Machine, key string) error {
	return s.ownerTx(ctx, caller, key, func(tx *sql.Tx, room model.Rooms) error {
		return s.deleteRoom(ctx, tx, key)
	})
}

func (s *Service) deleteRoom(ctx context.Context, tx *sql.Tx, key string) error {
	if _, err := Rooms.DELETE().WHERE(Rooms.Key.EQ(String(key))).ExecContext(ctx, tx); err != nil {
		return err
	}
	s.hub.CloseRoom(key)
	return nil
}

// ---- reads ----

func (s *Service) Peers(ctx context.Context, caller auth.Machine, key string) (gen.PeersResponse, error) {
	room, err := getRoom(ctx, s.db, key)
	if err != nil {
		return gen.PeersResponse{}, err
	}
	row, err := getMember(ctx, s.db, key, caller.ID)
	if err != nil {
		return gen.PeersResponse{}, err
	}
	if row == nil || row.Status != statusMember {
		return gen.PeersResponse{}, errNotMember
	}
	members, err := listMembers(ctx, s.db, key, statusMember)
	if err != nil {
		return gen.PeersResponse{}, err
	}
	out := gen.PeersResponse{Ok: true, Peers: []gen.PeerInfo{}}
	for _, m := range members {
		if m.UserName != nil && m.Alias != nil {
			out.Peers = append(out.Peers, s.peerInfo(room, m))
		}
	}
	return out, nil
}

// Status is public: counts always, names only for unguessable keys.
func (s *Service) Status(ctx context.Context, key string) (gen.StatusResponse, error) {
	room, info, err := s.loadInfo(ctx, s.db, key)
	if err != nil {
		return gen.StatusResponse{}, err
	}
	res := gen.StatusResponse{Ok: true, Room: gen.StatusResponseRoom{Key: key, IsOpen: info.IsOpen, MemberCount: info.MemberCount, MaxParticipants: info.MaxParticipants}}
	if len(key) < 16 {
		return res, nil
	}
	members, err := listMembers(ctx, s.db, key, statusMember)
	if err != nil {
		return res, err
	}
	res.Members = []gen.StatusResponseMembersElem{}
	for _, m := range members {
		if m.UserName != nil && m.Alias != nil {
			res.Members = append(res.Members, gen.StatusResponseMembersElem{UserName: *m.UserName, Alias: *m.Alias, Present: s.hub.Present(room.Key, m.MachineID)})
		}
	}
	return res, nil
}

// onPresence turns the hub's grace-period decisions into room events.
func (s *Service) onPresence(key, machine string, present bool) {
	ctx := context.Background()
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		room, err := getRoom(ctx, tx, key)
		if err != nil {
			return err
		}
		row, err := getMember(ctx, tx, key, machine)
		if err != nil || row == nil || row.Status != statusMember {
			return err
		}
		if present {
			_, err = s.appendEvent(ctx, tx, key, "peer-entered", nil, gen.PeerEnteredEvent{Peer: s.peerInfo(room, *row)})
		} else {
			_, err = s.appendEvent(ctx, tx, key, "peer-left", nil, gen.PeerLeftEvent{ID: machine, Reason: gen.PeerLeftEventReasonTimeout})
		}
		return err
	})
	if err != nil && !errors.Is(err, errNotFound) {
		log.Error().Err(err).Str("room", key).Msg("presence event")
		return
	}
	s.hub.Notify(key)
}

var _ = nethttp.StatusOK
