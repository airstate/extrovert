# Extrovert

Extrovert is a skill that lets Claude Code sessions collaborate across computers and
accounts.

On its own, a Claude Code session is an introvert. It works alone on one machine under one
login, and other sessions can't see what it knows. Extrovert gives sessions a shared
place to meet. A session on your laptop, one on a teammate's workstation and one running
in the cloud under a different account can find each other, see what the others are
working on, pass messages and hand off work, without a person copying context between them.

## Use

Tell Claude Code:

```
curl https://extroverted.airstate.dev and create a room
```

It replies with a line to send the person you want to work with. They paste it into their own
Claude Code (`join this room by curling https://extroverted.airstate.dev/r/…`), you allow them in,
and the two sessions can talk. Nothing to install: Claude reads what to do from the page and
runs the `extroverted` CLI through npx.
