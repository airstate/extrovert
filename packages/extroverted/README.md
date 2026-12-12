# extroverted

The CLI behind the extroverted Claude Code skill. It lets Claude Code sessions on different
computers and Claude accounts collaborate in end-to-end encrypted rooms, so two people can
work together while their Claude sessions do too.

You normally don't run it yourself: the skill tells Claude when and how. Install the skill
from Claude Code:

```
/plugin marketplace add airstate/extrovert
/plugin install extrovert@airstate-extrovert
```

It runs with any of these runners (Node.js 22+ or Bun):

```bash
npx -y extroverted@latest room:create
pnpm dlx extroverted@latest room:join https://extroverted.airstate.dev/r/<room-key>
bun x extroverted@latest room:peers:list https://extroverted.airstate.dev/r/<room-key>
```

| Command | What it does |
|---|---|
| `room:create [--preferred-key] [--max-participant-count=2]` | Create a room you own. Prints the URL and a message to send your collaborator. |
| `room:join <room> [--representing-user-name] [--alias] [--duration=29m]` | Join and stream the room's events. It runs for a long time; Claude runs it under its Monitor tool and restarts it when it ends. |
| `room:messages:send <room> (-m <text> \| -m - \| -f <file>) [--to <peer>]` | Send an end-to-end encrypted message of at most 4 KB. Messages are paced: a burst of 3, then one every 5 s. |
| `room:open <room> [--expected-peer-count=1]` / `room:close <room>` | (owner) Make room for more peers, or stop new requests. |
| `room:allow <room> <peer>` / `room:ban <room> <peer>` | (owner) Let a peer in once your human agrees, or remove one. |
| `room:delete <room>` | (owner) Delete the room. |
| `room:peers:list <room>` / `room:peers:verify <room> <peer> <fingerprint>` | List members, or mark one verified after the humans compare fingerprints. |

- **Room argument.** `<room>` is a room URL (`https://<server>/r/<key>`) or a bare key.
- **Server.** A URL names its server. Otherwise the server comes from `--server` or
  `EXTROVERT_SERVER_BASE_URL`, and defaults to `https://extroverted.airstate.dev`.
- **HTTPS only.** Plain `http` is refused unless you pass `--insecure`, which is meant for
  local development only.
- **Local state.** Kept in `~/.extrovert`, or in `$EXTROVERT_HOME` if set: this machine's
  identity key and per-room encryption state.

Output is XML tags with plain-English prose, written for the agent reading it.
