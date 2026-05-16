# v3 backlog

v2 is complete. The work shipped in commits `b5af614..5d5260f` against
the plan at `~/.claude/plans/refresh-on-this-project-hidden-rabbit.md`:

- A1: `docs/FEDERATION.md`
- A2: OS bundle pull (`-bundle`, `-bundle-poll`, `-trust-bundle-config`,
  `-bundle-poll-timeout`)
- A3: stream mount kind + `live: stream:` source kind
- A4: `ObjInfo.Metadata` surfaced as `Author:` in OS provenance
- B1: connection identity footer tile
- B2: provenance rendering + `publishedBy` on Mount
- B3: NATS-access audit-log schema pinned in docs
- C1: block-form shortcodes, `kv-show` reinstated
- C2: PathMap consistency, originCheck doc, readSSEEvent cleanup
- Mutation-tested test backfill (`5d5260f`)

This file is now the v3 backlog. The session that picks it up should
reconfirm the locked v3 vision in memory
(`~/.claude/projects/-Users-weldon-build-projects-tools-nats-portal/memory/project_v2_vision_constraints.md`)
before scoping any of these items — several are explicit non-goals
under the current direction.

## Confirmed v3 candidates

These were explicitly named in the v2 plan as v3 work. Pick by user
value; none have hidden dependencies on each other.

### NKey-signed assets / publisher signature verification

Per-asset signatures so a reader can verify a published artifact's
origin independent of which NATS server delivered it. The locked v2
constraint kept this out (NATS perms only); v3 enters when there's
real demand or a real threat model. Touch points: the existing
`ObjInfo.Metadata` and stream `Headers` already give surfaces for a
`Nats-Signature` convention; a verifier wraps the existing render
path.

### Union / publisher-prefix-multiplexed KV mounts

Aggregate multiple KV buckets under a single URL prefix
(`/wiki/` → `[wiki-alice, wiki-bob, wiki-carol]`). Requires a
collision policy (per-publisher subprefix `/wiki/alice/...` vs.
deterministic shadowing). The `Mount` struct accommodates this
additively; v2 stream mounts cover the feed/timeline case in the
interim.

### JWT-claim UI parsing

Surface the user's NATS subject (the JWT's `sub` claim) in the
identity tile. v2 deliberately did not add `nats.go/jwt/v2` as a
dependency; v3 can if the value justifies it.

### `keyToPath` arbitrary transform DSL

v2 ships `identity` and `dot-to-slash` only. Lift to a small
expression language when a real case requires more.

### `onChange: reload` policy

Plan called for `ignore` / `notify` / `reload`. v2 ships the first
two. `reload` would issue an SSE reload event on KV/OS digest change.
Coordinate with the existing `/_/reload` SSE infrastructure.

### Dynamic-mount frontmatter `live:` allowlist

KV/stream-mounted pages currently have their `live:` frontmatter
dropped entirely (audit-logged). v3 could honor it gated by a
per-mount `live.allowBuckets` / `allowObjects` / `allowStreams`
allowlist. The defense-in-depth posture is documented in
`docs/SECURITY.md`.

### Class-only chroma formatter

CSS-only change, lets us drop `style-src 'unsafe-inline'` from the
CSP. See `internal/render/markdown.go`. Needs a theme decision.

### Render cache keyed on FS-layer-digest

Premature in v1 and v2. Defer until profiling shows a real cost.

## Code-residual items found during v2 verification

Small, well-scoped, can land any time.

### Custom `ItemUrl` template support for stream mounts

v2 stream mounts only support the default `seq-{{.Sequence}}` URL
shape. The schema accepts a custom `itemUrl` template but the
inbound URL parser always looks for `seq-N` (see
`internal/server/mounts.go::parseStreamSeq`). Honoring custom
templates needs an inverse-routing strategy (likely subject filter +
template-match lookup). Worth a doc note in `docs/SOURCES.md` until
the runtime support lands.

### nats CLI `-H` vs `ObjectMeta.Metadata` (A4 follow-up)

The nats CLI's `-H Header:Value` populates `nats.Header`, not the
typed `Metadata map[string]string`. A4's `Author:` rendering reads
typed `Metadata` per the
[`natsgo-kv-headers-not-exposed`](~/.claude/projects/-Users-weldon-build-projects-tools-nats-portal/memory/project_natsgo_kv_headers_gap.md)
project memory. Either:

1. doc-only: tell operators to set Metadata programmatically (e.g.
   via a small `nats-portal publish` subcommand), or
2. small adapter fallback: also read `info.Headers["Nats-Author"]`
   when `info.Metadata["Nats-Author"]` is absent.

Low priority; integration test `TestObjInfoMetadata` proves the
typed path works.

### Configurable bundle size caps

`internal/content/bundle.go` hardcodes `maxFileBytes = 50 MB` and
`maxBundleBytes = 500 MB` with `// TODO: make configurable` notes.
Bump to flags or `BundleConfig` fields when an operator needs to
publish larger artifacts.

### `internal/mounts/streammount.go` was a planned-but-not-created file

The v2 plan called for a `streammount.go` helpers file in the
`mounts` package. The helpers (`parseStreamSeq`, `streamListLimit`)
landed in `internal/server/mounts.go` instead, since they consume
HTTP types directly. No functional gap; just a doc-vs-code drift
worth refactoring out if `mounts/` grows new stream-related logic.

## Explicit v3 non-goals (per locked vision)

These were named as non-goals when the v2 plan was approved. A
session that wants to revisit must re-confirm with the user before
scoping.

- Browser publishing / upload UI
- Multi-tenant browser auth (one portal serving many users)
- Cross-account JWT delegation
- Central federation / discovery registry
- Public read-only view to non-NATS browsers
