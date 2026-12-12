// One room on one server, from this machine's point of view: the API calls, peer pinning,
// pairwise key exchange and message sealing, with every ratchet step persisted under the
// state lock before anything is sent.
import { nanoid } from 'nanoid';

import { type Identity } from './crypto/identity.js';
import { type Context, createOffer, KxError, newPair, type Offer, receiveOffer } from './crypto/kx.js';
import { type Envelope, needsRekey, open, RatchetError, seal } from './crypto/ratchet.js';
import { ApiError } from './errors.js';
import type * as T from './gen/types.js';
import * as V from './gen/validators.js';
import { call, type Session } from './http.js';
import { KnownPeers, RoomState } from './state.js';

/** Everything a recipient may trust about a message travels inside the ciphertext. */
export interface Plaintext {
    bid: string;
    rcpt: number;
    direct: boolean;
    body: string;
}

export type PinResult = 'ok' | 'changed';

export class Room {
    readonly session: Session;
    readonly ctx: Context;
    readonly state: RoomState;
    readonly known: KnownPeers;
    private readonly base: string;

    constructor(
        readonly origin: string,
        readonly key: string,
        readonly identity: Identity,
        home: string,
        fetchImpl?: typeof globalThis.fetch,
    ) {
        this.session = { origin, identity, ...(fetchImpl ? { fetch: fetchImpl } : {}) };
        this.ctx = { origin, room: key, self: identity };
        this.state = new RoomState(home, origin, key);
        this.known = new KnownPeers(home);
        this.base = `/api/v1/rooms/${encodeURIComponent(key)}`;
    }

    get self(): string {
        return this.identity.machineId;
    }

    // ---- API ----

    join(names: { userName?: string | undefined; alias?: string | undefined }) {
        return call<T.JoinResponse>(this.session, 'POST', `${this.base}/join`, {
            ...(names.userName ? { representingUserName: names.userName } : {}),
            ...(names.alias ? { alias: names.alias } : {}),
        }, V.validateJoinResponse);
    }

    peers() {
        return call<T.PeersResponse>(this.session, 'GET', `${this.base}/peers`, undefined, V.validatePeersResponse);
    }

    openRoom(expectedPeerCount?: number) {
        return call<T.RoomResponse>(this.session, 'POST', `${this.base}/open`, expectedPeerCount ? { expectedPeerCount } : {}, V.validateRoomResponse);
    }

    closeRoom() {
        return call<T.RoomResponse>(this.session, 'POST', `${this.base}/close`, undefined, V.validateRoomResponse);
    }

    allow(peerId: string) {
        return call<T.RoomResponse>(this.session, 'POST', `${this.base}/allow`, { peerId }, V.validateRoomResponse);
    }

    ban(peerId: string) {
        return call<T.RoomResponse>(this.session, 'POST', `${this.base}/ban`, { peerId }, V.validateRoomResponse);
    }

    remove() {
        return call<T.OkResponse>(this.session, 'DELETE', this.base, undefined, V.validateOkResponse);
    }

    // ---- peers and keys ----

    /** Pins a peer's identity key on first sight and makes sure a pair state exists. */
    async pin(peer: T.PeerInfo): Promise<PinResult> {
        if (peer.id === this.self) return 'ok';
        if ((await this.known.pin(peer.id, peer.identityKey)) === 'changed') return 'changed';
        await this.state.updatePair(peer.id, (pair) => (pair ? { result: undefined } : { pair: newPair(peer.id, peer.identityKey), result: undefined }));
        return 'ok';
    }

    hasKey(peerId: string): boolean {
        return Boolean(this.state.pair(peerId)?.current);
    }

    /** Starts (or refreshes) the exchange with a peer unless one is already in flight. */
    async startExchange(peerId: string, force = false): Promise<void> {
        const offer = await this.state.updatePair(peerId, (pair) => {
            if (!pair) return { result: undefined };
            const due = !pair.current || needsRekey(pair, Date.now());
            if (pair.pending || (!due && !force)) return { result: undefined };
            const made = createOffer(this.ctx, pair);
            return { pair: made.pair, result: made.offer };
        });
        if (offer) await this.postOffer(peerId, offer);
    }

    private async postOffer(peerId: string, offer: Offer): Promise<void> {
        try {
            await call<T.SeqResponse>(this.session, 'POST', `${this.base}/key-offers`, { offer }, V.validateSeqResponse);
        } catch (error) {
            if (!(error instanceof ApiError) || error.code !== 'stale_epoch') throw error;
            // We lost state (or fell behind): jump past the pair's highest epoch, once.
            const atLeast = (error.details.highestEpoch ?? 0) + 1;
            const retry = await this.state.updatePair(peerId, (pair) => {
                if (!pair) return { result: undefined };
                const { pending: _stale, ...rest } = pair;
                const made = createOffer(this.ctx, rest, { atLeast });
                return { pair: made.pair, result: made.offer };
            });
            if (retry) await call<T.SeqResponse>(this.session, 'POST', `${this.base}/key-offers`, { offer: retry }, V.validateSeqResponse);
        }
    }

    /** Handles a relayed offer. Returns whether a key is now established with that peer. */
    async receiveOffer(offer: Offer): Promise<{ established: boolean; changed?: boolean }> {
        let reply: Offer | undefined;
        let established = false;
        try {
            await this.state.updatePair(offer.from, (pair) => {
                if (!pair) return { result: undefined };
                const res = receiveOffer(this.ctx, pair, offer, Date.now());
                reply = res.reply;
                established = res.established;
                return { pair: res.pair, result: undefined };
            });
        } catch (error) {
            if (error instanceof KxError && (error.code === 'identity_changed' || error.code === 'id_mismatch')) return { established: false, changed: true };
            if (error instanceof KxError) return { established: false };
            throw error;
        }
        if (reply) await this.postOffer(offer.from, reply);
        return { established };
    }

    // ---- messages ----

    /** Seals one copy per recipient that has a key; the counters are persisted before return. */
    async sealFor(recipients: string[], plaintext: Plaintext): Promise<{ envelopes: Envelope[]; missingKey: string[] }> {
        const envelopes: Envelope[] = [];
        const missingKey: string[] = [];
        const bytes = new TextEncoder().encode(JSON.stringify(plaintext));
        for (const peerId of recipients) {
            const envelope = await this.state.updatePair(peerId, (pair) => {
                if (!pair?.current) return { result: undefined };
                const sealed = seal(this.ctx, pair, bytes);
                return { pair: sealed.pair, result: sealed.envelope };
            });
            if (envelope) envelopes.push(envelope);
            else missingKey.push(peerId);
        }
        return { envelopes, missingKey };
    }

    postMessage(bid: string, envelopes: Envelope[], to?: string[]) {
        return call<T.SeqResponse>(this.session, 'POST', `${this.base}/messages`, { bid, envelopes, ...(to ? { to } : {}) }, V.validateSeqResponse);
    }

    /** Decrypts an envelope addressed to us. Throws RatchetError on replay or tampering. */
    async open(envelope: Envelope): Promise<{ plaintext: Plaintext; missing: number }> {
        return this.state.updatePair(envelope.from, (pair) => {
            if (!pair) throw new RatchetError('no_key');
            const opened = open(this.ctx, pair, envelope, Date.now());
            const plaintext = JSON.parse(new TextDecoder().decode(opened.plaintext)) as Plaintext;
            return { pair: opened.pair, result: { plaintext, missing: opened.missing } };
        });
    }
}

/** Broadcast id: one per message, shared by every recipient's envelope. */
export const newBid = (): string => nanoid();
