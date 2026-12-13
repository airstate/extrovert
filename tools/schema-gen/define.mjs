// The API contract, written once here and emitted as JSON Schema files under schema/.
// `pnpm --filter @extrovert/schema-gen gen` runs this, then gen.mjs.
// Rules: no oneOf (go-jsonschema can't generate it); every object closes additionalProperties;
// every file has a title (it names the generated Go/TS type); $refs are written relative.
import { mkdirSync, writeFileSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

const BASE = 'https://extroverted.airstate.dev/schema/';
const ROOT = join(dirname(fileURLToPath(import.meta.url)), '../../schema');

const MACHINE_ID = { type: 'string', pattern: '^[a-z2-7]{26}$' };
const B64U_32 = { type: 'string', pattern: '^[A-Za-z0-9_-]{43}$' };
// Hybrid post-quantum sizes: Ed25519 + ML-DSA-87 identity key (32 + 2592 bytes) and signature
// (64 + 4627 bytes); ML-KEM-1024 encapsulation key and ciphertext (1568 bytes each).
// Exact lengths go in min/maxLength: Go's regexp caps repeat counts at 1000.
const b64uOf = (chars) => ({ type: 'string', pattern: '^[A-Za-z0-9_-]+$', minLength: chars, maxLength: chars });
const IDENTITY_KEY = b64uOf(3499);
const SIGNATURE = b64uOf(6255);
const KEM_BYTES = b64uOf(2091);
const ROOM_KEY = { type: 'string', pattern: '^[A-Za-z0-9_-]{12,64}$' };
// Names are shown to the other side's agent; restricting them keeps markup and prompt text out.
const NAME = { type: 'string', minLength: 1, maxLength: 64, pattern: "^[\\p{L}\\p{N}][\\p{L}\\p{N} ._'()-]*$" };
const BID = { type: 'string', pattern: '^[A-Za-z0-9_-]{21}$' };
const SEQ = { type: 'integer', minimum: 1 };
const EPOCH = { type: 'integer', minimum: 1, maximum: 4294967295 };
const COUNT = { type: 'integer', minimum: 0 };
const MAX_PARTICIPANTS = { type: 'integer', minimum: 2, maximum: 16 };
// 4096-byte body + JSON wrapper (<=512) + 16-byte tag, base64url without padding.
const CT = { type: 'string', pattern: '^[A-Za-z0-9_-]+$', maxLength: 6166 };
const BOOL = { type: 'boolean' };
const VIA = { type: 'string', enum: ['own', 'rejoined', 'accepted'] };

export const ERROR_CODES = ['invalid_request', 'unauthorized', 'not_member', 'not_owner', 'at_capacity', 'room_closed', 'banned',
    'room_key_taken', 'rate_limited', 'slow_down', 'message_too_large', 'room_full', 'stale_epoch', 'not_found', 'internal',
    'unknown_identity', 'client_outdated'];
export const EVENT_TYPES = ['room-joined', 'request-sent', 'room-at-capacity', 'room-closed', 'room-opened', 'join-requested',
    'banned', 'room-deleted', 'peer-entered', 'peer-left', 'peer-updated', 'kx-offer', 'message'];

const ref = (path) => ({ $ref: BASE + path });
const obj = (properties, required = Object.keys(properties), extra = {}) => ({
    type: 'object', additionalProperties: false, properties, ...(required.length ? { required } : {}), ...extra,
});
const ok = (properties = {}, required = Object.keys(properties)) => obj({ ok: { const: true }, ...properties }, ['ok', ...required]);
const ROOM = ref('common/room-info.json');
const PEER = ref('common/peer-info.json');

const SCHEMAS = {
    // ---- shared shapes ----
    'common/peer-info.json': ['PeerInfo', obj({ id: MACHINE_ID, identityKey: IDENTITY_KEY, userName: NAME, alias: NAME, isOwner: BOOL, present: BOOL })],
    'common/room-info.json': ['RoomInfo', obj({ key: ROOM_KEY, url: { type: 'string', format: 'uri' }, ownerId: MACHINE_ID, isOpen: BOOL, memberCount: COUNT, maxParticipants: MAX_PARTICIPANTS })],
    // kind "init" carries ek, kind "resp" carries ct (no oneOf; the CLI checks the pairing).
    'common/kx-offer.json': ['KxOffer', obj({
        v: { type: 'integer', const: 2 }, kind: { type: 'string', enum: ['init', 'resp'] }, from: MACHINE_ID, to: MACHINE_ID, epoch: EPOCH,
        eph: B64U_32, ek: KEM_BYTES, ct: KEM_BYTES, sig: SIGNATURE,
    }, ['v', 'kind', 'from', 'to', 'epoch', 'eph', 'sig'])],
    'common/msg-envelope.json': ['MsgEnvelope', obj({
        v: { type: 'integer', const: 1 }, from: MACHINE_ID, to: MACHINE_ID, epoch: EPOCH, n: { type: 'integer', minimum: 1 },
        nonce: { type: 'string', pattern: '^[A-Za-z0-9_-]{32}$' }, ct: CT,
    })],
    'common/error.json': ['ErrorResponse', obj({
        ok: { const: false },
        error: obj({ code: { type: 'string', enum: ERROR_CODES }, pointer: { type: 'string' }, retryAfterMs: COUNT, highestEpoch: COUNT }, ['code']),
    })],

    // ---- requests and responses ----
    'api/identity.req.json': ['IdentityRequest', obj({ identityKey: IDENTITY_KEY })],
    'api/room-create.req.json': ['RoomCreateRequest', obj({ preferredKey: { type: 'string', pattern: '^[a-z0-9-]{12,64}$' }, maxParticipantCount: MAX_PARTICIPANTS }, [])],
    'api/room-create.res.json': ['RoomCreateResponse', ok({ room: ROOM, joinMessage: { type: 'string' } })],
    'api/join.req.json': ['JoinRequest', obj({ representingUserName: NAME, alias: NAME }, [])],
    'api/join.res.json': ['JoinResponse', ok({
        status: { type: 'string', enum: ['joined', 'requested', 'waiting'] }, via: VIA,
        reason: { type: 'string', enum: ['at_capacity', 'closed'] }, room: ROOM, self: PEER,
    }, ['status', 'room'])],
    'api/key-offer.req.json': ['KeyOfferRequest', obj({ offer: ref('common/kx-offer.json') })],
    'api/message-send.req.json': ['MessageSendRequest', obj({
        bid: BID,
        envelopes: { type: 'array', minItems: 1, maxItems: 15, items: ref('common/msg-envelope.json') },
        to: { type: 'array', minItems: 1, maxItems: 15, items: MACHINE_ID, uniqueItems: true },
    }, ['bid', 'envelopes'])],
    'api/seq.res.json': ['SeqResponse', ok({ seq: SEQ })],
    'api/open.req.json': ['OpenRequest', obj({ expectedPeerCount: { type: 'integer', minimum: 1, maximum: 15 } }, [])],
    'api/peer-ref.req.json': ['PeerRefRequest', obj({ peerId: MACHINE_ID })],
    'api/ok.res.json': ['OkResponse', ok()],
    'api/room.res.json': ['RoomResponse', ok({ room: ROOM })],
    'api/peers.res.json': ['PeersResponse', ok({ peers: { type: 'array', items: PEER } })],
    'api/status.res.json': ['StatusResponse', ok({
        room: obj({ key: ROOM_KEY, isOpen: BOOL, memberCount: COUNT, maxParticipants: MAX_PARTICIPANTS }),
        members: { type: 'array', items: obj({ userName: NAME, alias: NAME, present: BOOL }) },
        // The owner's name for the room page's invitation; like members, only for long keys.
        ownerName: NAME,
    }, ['room'])],

    // ---- SSE events: the envelope's data is validated against events/<type>.json ----
    'events/envelope.json': ['EventEnvelope', obj(
        { seq: SEQ, at: { type: 'string', format: 'date-time' }, type: { type: 'string', enum: EVENT_TYPES }, data: { type: 'object' } },
        undefined,
        { description: "Every SSE event. 'data' is validated against events/<type>.json (no oneOf, so every generator handles it)." },
    )],
    'events/room-joined.json': ['RoomJoinedEvent', obj({ via: VIA, acceptedBy: MACHINE_ID, room: ROOM }, ['via', 'room'])],
    'events/request-sent.json': ['RequestSentEvent', obj({ room: ROOM })],
    'events/room-at-capacity.json': ['RoomAtCapacityEvent', obj({ room: ROOM })],
    'events/room-closed.json': ['RoomClosedEvent', obj({ room: ROOM })],
    'events/room-opened.json': ['RoomOpenedEvent', obj({ room: ROOM })],
    'events/join-requested.json': ['JoinRequestedEvent', obj({ peer: PEER })],
    'events/banned.json': ['BannedEvent', obj({}, [])],
    'events/room-deleted.json': ['RoomDeletedEvent', obj({}, [])],
    'events/peer-entered.json': ['PeerEnteredEvent', obj({ peer: PEER })],
    'events/peer-left.json': ['PeerLeftEvent', obj({ id: MACHINE_ID, reason: { type: 'string', enum: ['left', 'banned', 'timeout'] } })],
    'events/peer-updated.json': ['PeerUpdatedEvent', obj({ peer: PEER })],
    'events/kx-offer.json': ['KxOfferEvent', obj({ offer: ref('common/kx-offer.json') })],
    'events/message.json': ['MessageEvent', obj({
        bid: BID, from: MACHINE_ID,
        to: { type: 'array', items: MACHINE_ID, description: 'Absent for a broadcast.' },
        envelope: ref('common/msg-envelope.json'),
    }, ['bid', 'from', 'envelope'])],
};

function relativize(node, here) {
    if (Array.isArray(node)) return node.map((v) => relativize(v, here));
    if (node && typeof node === 'object') {
        return Object.fromEntries(Object.entries(node).map(([k, v]) =>
            [k, k === '$ref' && typeof v === 'string' && v.startsWith(BASE) ? relative(dirname(here), v.slice(BASE.length)) : relativize(v, here)]));
    }
    return node;
}

for (const [rel, [title, body]] of Object.entries(SCHEMAS)) {
    const doc = { $schema: 'https://json-schema.org/draft/2020-12/schema', $id: BASE + rel, title, ...relativize(body, rel) };
    mkdirSync(dirname(join(ROOT, rel)), { recursive: true });
    writeFileSync(join(ROOT, rel), `${JSON.stringify(doc, null, 2)}\n`);
}
console.log(`define: ${Object.keys(SCHEMAS).length} schemas`);
