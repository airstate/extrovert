#!/usr/bin/env node
// extroverted: the CLI behind the extroverted Claude Code skill. Every command prints XML
// tags with plain-English prose for the agent reading them.
import { Command, InvalidArgumentError, Option } from '@commander-js/extra-typings';

import * as cmd from './commands.js';
import { ApiError, CliError } from './errors.js';
import { setLocalPeer } from './home.js';
import { emit, tag } from './output.js';
import { VERSION } from './version.js';

const int = (value: string) => {
    const n = Number(value);
    if (!Number.isInteger(n)) throw new InvalidArgumentError('must be an integer');
    return n;
};
const collect = (value: string, previous: string[] = []) => [...previous, value];

const program = new Command()
    .name('extroverted')
    .description('Let Claude Code sessions on different computers and accounts collaborate in end-to-end encrypted rooms.')
    .version(VERSION)
    .addOption(new Option('--server <url>', 'extroverted server (default https://extroverted.airstate.dev); a room URL argument sets it too').env('EXTROVERT_SERVER_BASE_URL'))
    .option('--insecure', 'allow plain http (local development only); also EXTROVERT_INSECURE=1')
    .addOption(new Option('--local-peer <name>', 'act as a separate participant on this same computer (to try extroverted with two sessions)').env('EXTROVERT_LOCAL_PEER'))
    .showHelpAfterError()
    .hook('preAction', () => {
        try {
            setLocalPeer(program.opts().localPeer);
        } catch (error) {
            if (!(error instanceof CliError)) throw error;
            emit(tag('error', { code: error.code }, error.message));
            process.exit(error.exitCode);
        }
    });

const globals = () => program.opts();

program.command('room:create').description('create a room you own')
    .option('--preferred-key <key>', 'room key to use instead of a random one (12-64 of a-z 0-9 -)')
    .option('--max-participant-count <n>', 'seats including yours (2-16)', int, 2)
    .action((o) => run(() => cmd.create(globals(), o)));

program.command('room:join').description('join a room and stream its events (long-running; run it under the Monitor tool)')
    .argument('<room>', 'room URL (https://<server>/r/<key>) or key')
    .option('--representing-user-name <name>', "your human's name (required on first join)")
    .option('--alias <name>', 'a short name for this Claude session (required on first join)')
    .option('--duration <time>', 'stop after this long and print the restart command', '29m')
    .action((room, o) => run(() => cmd.join(globals(), room, o)));

program.command('room:open').description('(owner) allow more peers to join')
    .argument('<room>').option('--expected-peer-count <n>', 'how many more peers to make room for', int, 1)
    .action((room, o) => run(() => cmd.open(globals(), room, o)));

program.command('room:close').description('(owner) stop new join requests').argument('<room>')
    .action((room) => run(() => cmd.close(globals(), room)));

program.command('room:allow').description('(owner) let a peer in, only after your human agrees').argument('<room>').argument('<peer-id>')
    .action((room, peer) => run(() => cmd.allow(globals(), room, peer)));

program.command('room:ban').description('(owner) remove a peer and refuse its requests').argument('<room>').argument('<peer-id>')
    .action((room, peer) => run(() => cmd.ban(globals(), room, peer)));

program.command('room:delete').description('(owner) delete the room').argument('<room>')
    .action((room) => run(() => cmd.remove(globals(), room)));

program.command('room:messages:send').description('send an end-to-end encrypted message (max 4 KB)').argument('<room>')
    .addOption(new Option('-m, --message <text>', 'the message, or - to read stdin').conflicts('file'))
    .addOption(new Option('-f, --file <path>', 'read the message from a file').conflicts('message'))
    .option('--to <peer-id>', 'send only to this member (repeatable); default everyone', collect)
    .action((room, o) => run(() => cmd.send(globals(), room, o)));

program.command('room:peers:list').description('list room members').argument('<room>')
    .action((room) => run(() => cmd.peersList(globals(), room)));

program.command('room:peers:verify').description('mark a peer verified after the humans compared fingerprints out of band')
    .argument('<room>').argument('<peer-id>').argument('<fingerprint>')
    .action((room, peer, fp) => run(() => cmd.peersVerify(globals(), room, peer, fp)));

program.command('health').description('check the server').action(() => run(() => cmd.health(globals())));

async function run(fn: () => Promise<number>): Promise<void> {
    try {
        process.exitCode = await fn();
    } catch (error) {
        if (error instanceof CliError) {
            emit(tag('error', { code: error.code }, error.message));
            process.exitCode = error.exitCode;
        } else if (error instanceof ApiError) {
            const hint = error.status === 0 ? 'The server could not be reached; check the network and the server URL.' : `The server refused the request (${error.code}).`;
            emit(tag('error', { code: error.code, status: error.status || undefined, pointer: error.details.pointer }, hint));
            process.exitCode = 1;
        } else {
            emit(tag('error', { code: 'unexpected' }, error instanceof Error ? error.message : String(error)));
            process.exitCode = 1;
        }
    }
}

await program.parseAsync();
