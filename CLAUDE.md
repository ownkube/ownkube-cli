# okctl, the Ownkube CLI

Go + Cobra, module `github.com/ownkube/okctl`. `make build` (→ `bin/okctl`), `make test`, `make lint`, `make generate`.

**What each command, package and wrapper does: [`docs/reference/architecture.md`](./docs/reference/architecture.md).** Grep it for the command before you change one, and update its entry in the same change.

## Public repo: don't leak internals

Everything committed here is world-readable: code, comments, strings, docs, this file and commit messages. Describe what okctl does, never how the platform works behind the API:

- No names of internal services, infrastructure vendors or platform tooling, and no private repo paths or design-doc numbers.
- No server-side routing, scaling, sleep/wake, draining or deploy mechanics, and no internal hostnames, namespaces, ports or environment details.
- A comment justifies client behaviour in client terms ("a hostname isn't accepted for every target").

When you spawn a subagent, always pass `model`: `sonnet` by default; `opus` for undecided design, diagnosis, auth, the API client contract, release tooling, or user-facing help text; `haiku` for mechanical edits that `go build` / `go test` will check.

## Layout

- `cmd/<resource>/`: one subpackage per resource, one file per command. `cmd/internal/ux/`: shared helpers. `internal/client/`: one wrapper per endpoint. `internal/api/`: **generated, never edit.** `api/openapi.json`: the source of truth for types.
- Subpackages must not import `cmd`; put shared state and helpers in `cmd/internal/ux`. Never add `cmd/<resource>_*.go`.

## Adding an endpoint or command

1. Get the new spec (`CLAUDE.local.md` says from where), then `make generate SPEC_SRC=<path>`. It needs `oapi-codegen` v2.8.0.
2. Add a wrapper in `internal/client/` that reuses `checkError` and an `errorsFromXxx` adapter.
3. Add `cmd/<resource>/<verb>.go`, attach it in that package's `New()`, and register a new package in `cmd/root.go`.
4. Call `ux.RequireClient()` first in `RunE`.
5. If it acts on one app, make `[app]` the first positional in `Use`. `ux.WireAppTargets` resolves it (argument, `--service` or link), so in `RunE` `args[0]` is always an id; declare `Args` for the full form. A command with its own `--service` resolves itself with `ux.ResolveScope` + `ux.ResolveApp`.

## Gotchas

- **Required + nullable fields are value types**, not pointers. Use `ux.Deref` and nil checks only on optional (`omitempty`) fields.
- **`oneOf` request bodies:** the typed call sends `{}`. Send raw bytes with the `...WithBodyWithResponse` variant (see `CreateDeployment`).
- The SSH username is the deployment ID (`LoginUser`); don't switch to the API's `username`. Host keys are pinned from the API, never trusted on first use.
- Defaults for a new app are resolved only on the server; send the create-only flags of `up` only when set.
- The settings PATCH replaces the whole block, so `config apply` lays the yaml over the live block.
- **Secrets:** never write a secret value to `ownkube.yaml`, argv, disk or an agent's config. `run` puts them only in the child's environment. `api` refuses full URLs, so the key never leaves the API host.
- `mcp serve` writes only JSON-RPC to stdout. Prompts go to stderr.

## Conventions

- Write to `cmd.OutOrStdout()`; return errors with `fmt.Errorf`, not `log.Fatal`. Branch on `ux.IsStructured()`: `ux.Print` for json/yaml, a rows table otherwise.
- Destructive commands confirm unless `--yes`.
- Config is in `~/.config/ownkube/` (`credentials.yaml` is 0600). API URL: `--api-url` > `OKCTL_API_URL` > config > `https://app.ownkube.io`. Organization: `--organization` > `OKCTL_ORGANIZATION` > this directory's link > config. `OKCTL_API_KEY` wins over `credentials.yaml`.
