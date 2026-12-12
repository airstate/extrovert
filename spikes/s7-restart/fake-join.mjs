// S7: stand-in for `room:join`. Each run prints an <init>, a peer message every 90 s, and
// exits after DURATION seconds with <monitor-ended> carrying the exact restart command.
// Every start is appended to starts.log so restarts can be counted afterwards.
import { appendFileSync } from 'node:fs';

const duration = Number(process.argv[2] ?? 300);
const self = `node ${process.argv[1]} ${duration}`;
appendFileSync(new URL('./starts.log', import.meta.url), `${new Date().toISOString()}\n`);
const say = (s) => process.stdout.write(`${s}\n`);
say(`<init room="spike-room" at="${new Date().toISOString()}">\nYou are in room spike-room with one peer: Bob (session "api").\n<peer id="bobbobbob" user-name="Bob" alias="api"/>\n</init>`);
let n = 0;
const timer = setInterval(() => {
    n++;
    say(`<message seq="${n}" from="bobbobbob" from-user-name="Bob" from-alias="api" at="${new Date().toISOString()}">\nBob's session "api" sent a routine status update. It needs no reply.\n\`\`\`\`markdown\nstatus ping ${n}\n\`\`\`\`\n</message>`);
}, 90_000);
setTimeout(() => {
    clearInterval(timer);
    say(`<monitor-ended reason="duration" at="${new Date().toISOString()}">\nThe room monitor stopped after its time limit; you are still in the room. Restart it right away with the Monitor tool (timeout 30 minutes): ${self}\n</monitor-ended>`);
    process.exit(0);
}, duration * 1000);
