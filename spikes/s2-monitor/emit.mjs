// S2: print multi-line XML event blocks, each in a single write, then exit early.
const blocks = [
  ['message', 'seq="1" from="peer-a" at="T"', 'Sam\'s session "sre" says hello.\n\n````markdown\nline one\nline two\n````'],
  ['peer-entered', 'seq="2" id="peer-b" user-name="Bob" alias="api"', 'Bob\'s session "api" entered the room.'],
  ['message', 'seq="3" from="peer-b" at="T"', 'Three body lines follow.\n\n````markdown\nalpha\nbeta\ngamma\n````'],
];
const total = Number(process.argv[2] ?? 180) * 1000;
const gap = total / (blocks.length + 1);
let i = 0;
const timer = setInterval(() => {
  const [tag, attrs, body] = blocks[i++];
  process.stdout.write(`<${tag} ${attrs}>\n${body}\n</${tag}>\n`);
  if (i === blocks.length) {
    clearInterval(timer);
    setTimeout(() => {
      process.stdout.write('<monitor-ended reason="duration">\nThe monitor stopped. Restart it with: node emit.mjs\n</monitor-ended>\n');
      process.exit(0);
    }, gap);
  }
}, gap);
