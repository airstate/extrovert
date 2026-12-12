# extrovert

Go service in `core/`: cobra CLI (`cli/`), gin (`http/`), config from env (`config/`),
a services container (`services/`), and SQLite with goose + go-jet (`db/`).
DEV_README.md has the dev loop.

## Rules

- `gofmt`, `go vet ./...`, `go test -race ./...` and `go mod tidy` must be clean before a commit.
- A schema change is a new goose file in `core/db/migrations`. Never edit an applied one.
  Then run `cd core && go run ./db/gen` and commit the regenerated `db/gen/extrovert`.
- Query through the generated jet tables (`core/db/gen/extrovert/table`), not raw SQL strings.
- Config is read only in `config.Load`. Every new variable gets a default, validation, a
  case in `config_test.go`, and a row in DEV_README's table. No test pins a default value.
- Long-lived dependencies go on `services.Services`. No package-level singletons.
- HTTP errors use the `{ok:false, error:{code}}` envelope with a stable code. Never send
  error text to clients.
- Comment only what isn't obvious from the code (invariants, workarounds, choices that
  look wrong), in one or two lines.
- Run tasks through `./tools/ravel.sh`. Bump ravel only by changing `version=` in that
  shim, `Dockerfile.mono`, and the `$schema` in `ravel.json` together.
- Dev runs inside Docker: `docker compose -f docker-compose.dev.yml up --build` starts one `mono` container
  whose single `rav watch dev` runs core and the UI. Run pnpm/Go commands for the stack inside it
  (`docker compose -f docker-compose.dev.yml exec mono sh`).
- `packages/extroverted` (npm `extroverted`) is strict TypeScript, ESM-only. Release by bumping
  its `version`; never run `npm publish` locally after the first release.
- GitHub Actions are pinned to full commit SHAs with a `# vX.Y.Z` comment. Never use a bare tag.
