import { validateMessageEvent, validatePeerEnteredEvent, validateRoomCreateRequest, validateEventEnvelope } from '../../packages/extroverted/src/gen/validators.js';

const cases: [string, (d: unknown) => boolean & {}, unknown][] = [
    ['room ok', validateRoomCreateRequest, { maxParticipantCount: 3 }],
    ['room bad count', validateRoomCreateRequest, { maxParticipantCount: 99 }],
    ['room short key', validateRoomCreateRequest, { preferredKey: 'abc' }],
    ['peer bad id', validatePeerEnteredEvent, { peer: { id: 'NOPE', identityKey: 'x'.repeat(43), userName: 'a', alias: 'b', isOwner: false, present: true } }],
    ['envelope bad date', validateEventEnvelope, { seq: 1, at: 'yesterday', type: 'message', data: {} }],
    ['message extra field', validateMessageEvent, { bid: 'a'.repeat(21), from: 'a'.repeat(26), envelope: { v: 1, from: 'a'.repeat(26), to: 'b'.repeat(26), epoch: 1, n: 1, nonce: 'n'.repeat(32), ct: 'c', extra: 1 } }],
];
const runtime = typeof (globalThis as { Bun?: { version: string } }).Bun !== 'undefined' ? 'bun' : `node ${process.versions.node}`;
for (const [name, validate, data] of cases) {
    const ok = validate(data);
    const errors = (validate as unknown as { errors?: { instancePath: string; keyword: string }[] }).errors ?? [];
    console.log(JSON.stringify({ runtime, name, ok, errors: errors.map((e) => `${e.instancePath} ${e.keyword}`) }));
}
