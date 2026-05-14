# v2 backlog

v1 is complete (see git log). The full plan that drove v1 lives at
`~/.claude/plans/i-have-the-essentials-typed-allen.md`; this file
captures what's left for v2 in a form a future session can pick up
from cold.

## Confirmed deferrals (intentional v1 cuts)

These were named-and-scoped in the v1 plan as v2 work. They have no
hidden surprises; pick whichever has the most user value next.

### Stream mounts (high impact, medium effort)

A `stream:` source kind in both `sources.yaml` mounts and per-page
frontmatter `live:`. Each enumerated message renders as a page.

- Schema sketch in the v1 plan under "Dynamic page mounts"
- `internal/mounts/streammount.go` and `internal/natsclient/stream.go`
  are the new files
- Wire into `internal/server/mounts.go` dispatch (`handleMountIndex`)
- Add a third arm to the `KV != nil` / `OS != nil` type-switches in
  `Entry.MaxItems()`, `Entry.IndexAt()`, `Entry.IndexTitle()` in
  `internal/mounts/registry.go:22-61` — these are easy to miss
- Open question: per-message URL shape (`/<prefix>/seq-<N>` is the
  plan default; `itemUrl` template maybe)

### `./site` runtime bundle pull (`-bundle`, `-bundle-poll`, `-trust-bundle-config`)

Pull a tarball from a NATS Object Store bucket at startup, cache under
`~/.cache/nats-portal/<bundle>/<digest>/`, layer above `./content/` in
the FS priority chain. Plan section: "Layered content FS".

- Atomic temp-file + rename for the cache write (don't leave half-pulls)
- `sources.yaml` from a bundle is rejected unless `-trust-bundle-config`
  (the prod-binary-must-not-be-reconfigured-by-NATS rule)
- Bundle pulls use the user's same NATS creds (consistent identity)

### Code-span-aware shortcode parsing (prerequisite for block-form)

Currently shortcode references inside backtick code spans get expanded
(then either substituted or replaced with error comments). Workaround
in v1: don't write shortcode literals inside code spans. Real fix:
parse markdown structure first, only expand outside code spans.

This is a **prerequisite** for block-form shortcodes (next item) — a
block-form parser handling multiline content must already understand
goldmark's code-span (and fenced-code) boundaries. Doing block-form
first means redoing the parser; doing code-span-aware first is
reusable.

### Block-form shortcodes (and reinstating `kv-show`)

The v1 inline-only shortcode model can't usefully wrap visible content,
which is why `kv-show` was dropped. Block form would parse
`{{kv-show id="x"}}body content here{{/kv-show}}` and emit
`<span data-show="$x"><!-- body content --></span>` so toggling the
span actually toggles surrounding content.

- Affects `internal/render/shortcodes.go` parser (currently a single
  regex on inline matches)
- Need to coexist with goldmark code-span boundaries (see prereq above)
- Doc updates in `docs/AUTHORING.md`

### `keyToPath` arbitrary transform DSL

v1 ships `identity` and `dot-to-slash` only. If users hit cases that
need more, lift `keyToPath` to a small expression language. No
demand seen yet; defer until there is.

### `onChange: reload` policy

Plan called for `ignore` / `notify` / `reload`. v1 ships the first two.
`reload` would issue a SSE reload event when the source's underlying
content changes (vs. `notify` which just shows a "new version" badge).
Coordinate with the existing `/_/reload` SSE infrastructure.

### Render cache keyed on FS-layer-digest

Premature optimization in v1. Defer until profiling shows a real cost.

### Class-only chroma formatter

CSS-only change, but needs theme decisions. Lets us drop
`style-src 'unsafe-inline'` from the CSP. See `internal/render/markdown.go`.

### Dynamic-mount frontmatter `live:` allowlist

v1 just ignores `live:` declarations in KV-mounted page values
(rendered as badges). v2 could honor them gated by a per-mount
`live.allowBuckets` / `allowObjects` / `allowStreams` allow-list.
The defense-in-depth posture is documented in `docs/SECURITY.md`.

## Code-review items deferred

From the in-session adversarial review and the code-reviewer agent
pass. None block v1, all are worth picking up in v2.

| Severity | Where | What |
| -------- | ----- | ---- |
| Minor (style) | `internal/server/mounts.go:170` | `handleOSMountObject` calls `e.PathMap.AllowKey(suffix)` directly while `handleKVMountPage` uses `PathToKey`. Equivalent for OS today (always identity mode); inconsistent. |
| Minor | `internal/server/middleware.go:39` + `docs/OPERATIONS.md` | `originCheck` allows POST with no `Origin` header (intentional for non-browser clients on loopback). Worth a doc comment in code AND one sentence under "Common errors" in OPERATIONS.md so operators hitting a silent 403 from a curl-based health check have a starting point. |
| Minor (test infra) | `internal/server/integration_test.go::readSSEEvent` | Goroutine leak when the timeout path fires; resolves when `defer resp.Body.Close()` runs. Cosmetic. |
| Minor | `internal/server/server.go::probeAll` | Now that all natsclient probe methods are ctx-aware (see git log), `probeAll` could derive a `context.WithTimeout(ctx, budget)` and let the underlying NATS calls return immediately when the budget fires, rather than the current "return early but leave goroutines waiting on parent ctx" pattern. Tightens the goroutine-leak window from the request lifetime to the budget. |

## Operational follow-ups

- Tag v1 (`git tag v1.0.0` once you're satisfied)
- Consider a CI workflow (GitHub Actions for `make test-all`)
- Decide on a public repo location (the module path is
  `github.com/johnweldon/nats-portal` but no remote is configured)

## Quick re-orientation for a future session

Project root: `/Users/weldon/build/projects/tools/nats-portal/`

Key files for v2 work:

- `internal/render/shortcodes.go` — shortcode registry; touch for block-form
- `internal/mounts/manifest.go` — sources.yaml schema; extend for streams
- `internal/mounts/registry.go` — mount table; `Entry` already has
  the per-mount knobs that streams will need
- `internal/natsclient/` — adapter package; add `stream.go` here
- `cmd/root.go` — wires everything; new flags go here for `-bundle`
- `docs/SOURCES.md` — schema doc; update when schema changes
- `docs/AUTHORING.md` — frontmatter + shortcode reference

Run locally:

```sh
make build && ./site -port 0
make dev-nats   # in another terminal, requires nats-server in PATH
make test-all
```

The v1 plan describes the target system thoroughly; this file lists
what's NOT yet implemented.
