# AGENTS.md

Engineering and architecture contract for `neurouter`
(`github.com/neuraxes/neurouter`). For project layout, local setup,
configuration, and command reference, see `README.md`.

## Layering & Model Boundaries

```
client ──► server ──► service ──────► biz ─────────► data ──► storage / external services
                                       ▲               ▲
                                       │ declares      │ implements
                                       └─── Port IF ───┘
```

- **Unified data model**: Protobuf messages under `api/neurouter/v1/` are the
  canonical request, response, event, and model-spec types across all layers,
  aliased in `internal/biz/entity/`.
- **Outbound ports**: `internal/biz/repository/` declares outbound contracts and
  their supporting types only.
- **Provider & infrastructure adapters**: Owned by `internal/data/` (upstream
  provider SDK/gRPC clients, local rate limiters, telemetry exporters).

Cross-layer import prohibitions are enforced by `depguard` in `.golangci.yml`.
Two boundaries that `depguard` does not narrow further:

- `biz` may import `internal/conf` for routing and scheduling configuration.
- `cmd/neurouter` is the only package that wires all layers via Wire.

## Layer Responsibilities

### `internal/server`

- Construct HTTP and gRPC servers, configure middleware, and register native and
  compatibility handlers.
- Compatibility subpackages translate between third-party wire formats and
  `api/neurouter/v1` types, then delegate to `internal/service`. No business
  logic or direct `biz`/`data` access.

### `internal/service`

- Thin transport handlers (`RouterService`) delegating to `biz` use cases.
- No business rules, model election, or direct `data` access.

### `internal/biz`

- Owns routing and domain use cases, observability helpers, entity aliases,
  typed errors, and outbound port interfaces.
- **Errors** (`internal/biz/entity/errors.go`): Declare reason enums in
  `api/neurouter/v1/error_reason.proto`, build typed `Err<Cause>` vars with
  Kratos error helpers and `ErrorReason.String()`, and compare with `errors.Is`.

### `internal/data`

- Owns outbound implementations for `internal/biz/repository` interfaces:
  upstream providers, local rate limiters, and telemetry providers.
- Conversion between `api/neurouter/v1` types and provider wire formats lives in
  `convert.go` / `*_convert.go`.

## Code Conventions

- All code, comments, identifiers, commit messages, documentation, and CI output
  in this repository **should be written in clear, correct English**, unless the
  user explicitly specifies.
- **The code is the design of record.** There is no external design document;
  the code and its doc comments are the single source of truth for both _what_
  the system does and _why_. Never point a reader at a file outside the code (or
  a section number in one) — inline what they need.
- **Make names do the explaining.** Every type, struct/interface, field and
  function name must reflect its actual purpose, so that reading the code is
  normally enough to understand it. Fix an unclear name before adding a comment
  to compensate for it.
- **Prefer no comment when the code already speaks.** A comment that merely
  restates what the code plainly does is noise — omit it. Comment only what code
  cannot carry: non-obvious _why_, trade-offs, invariants, edge cases, and
  constraints.
- **Comments and docs reflect only the current state.** Never write diff-style
  history ("previously …", "changed from …", "no longer …") or phase labels ("v1
  …", "for now", "later …"). When modifying code, update or remove stale
  comments in place — never append to them. Explain the current invariant, not
  the change that led to it; history lives in git. Except for things like TODOs,
  Deprecated notices, etc.

## Code order

- **Inside a file: entry point and public functions first, then private helpers
  in call order.** Input/output types the entry point's signature directly names
  go immediately above it, except local error types.
- **Tests follow the order of what they cover.** A behavior suite orders its
  cases along the lifecycle it exercises; a serialization or conversion suite
  mirrors its type file's declaration order.

## Testing

- Use GoConvey (`Convey` / `So`, dot import allowed by `.golangci.yml`) in
  `*_test.go` files alongside the code under test.
- Compare protobuf messages with `google.golang.org/protobuf/proto.Equal`, not
  `ShouldEqual`.
- Isolate `service` and `biz` tests with lightweight fakes/stubs (shared in
  `mock_test.go`).
- Upstream integration tests mock the external client or transport. Conversion
  tests (`*_convert_test.go`) cover each role/modality branch.

## Verification, Commits & Security

- Formatting, import grouping, error/testing lints, and layer `depguard` rules
  are enforced by `.golangci.yml`. Before finishing a change, run:
  - `golangci-lint run ./...`
  - `golangci-lint fmt --diff ./...`
  - `buf lint`
  - `buf format --diff --exit-code`
  - `go test -race ./...`
- Use Conventional Commits (`feat:`, `fix:`, `refactor:`, `chore:`, `docs:`,
  `test:`). Commit regenerated files alongside their source changes.
