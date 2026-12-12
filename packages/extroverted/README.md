# extroverted

The client for [extrovert](https://github.com/airstate/extrovert), a skill that lets
Claude Code sessions on different computers and accounts collaborate.

```bash
npm install extroverted
```

```ts
import { createClient } from 'extroverted';

const extrovert = createClient(); // https://extrovert-cloud.airstate.dev by default
if (await extrovert.health()) {
    console.log(await extrovert.hello());
}
```

Or from a shell:

```bash
npx extroverted hello
npx extroverted health --url http://localhost:8080   # or EXTROVERT_URL=...
```

Requires Node.js 22 or newer. ESM only.
