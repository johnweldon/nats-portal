# Operations

## Logging

The binary writes structured logs to stderr via Go's `log/slog` text
handler. Default level is INFO; pass `-v` for DEBUG.

### Notable startup lines

| Message                       | Attributes                  | Meaning                                      |
| ----------------------------- | --------------------------- | -------------------------------------------- |
| `NATS configured`             | `url`, `mode`               | Auth mode picked. `mode` ∈ {creds, nkey, userpass, token, mtls, anonymous} |
| `NATS offline (...)`          | —                           | No NATS auth/URL set; site serves embedded content only |
| `dynamic mounts loaded`       | `count`                     | Number of mounts parsed from `sources.yaml`  |
| `open this URL in your browser:` | (URL with login fragment) | Print of the one-shot session URL            |

### Notable per-request lines

| Message              | Attributes                                | When                                    |
| -------------------- | ----------------------------------------- | --------------------------------------- |
| `origin rejected`    | `origin`, `expected`, `path`              | Cross-origin POST blocked               |
| `login: token reuse attempt` | —                                  | Single-use token redeemed twice         |
| `login: token mismatch` | —                                      | POST with the wrong token               |
| `page load` / `page render` | `path`, `err`                       | FS or render error on a static page     |
| `mount kv render`    | `bucket`, `key`, `err`                    | Render error on a KV-mounted page       |
| `download stream`    | `page`, `id`, `err`                       | Mid-stream OS error after headers sent  |
| `mount key rejected` (DEBUG) | `bucket`, `key`                   | Key excluded by `keyAllow`              |
| `content watcher error` | `err`                                  | fsnotify error                          |

## Audit log

Each NATS access probe will emit a structured slog line tagged `audit=true`
once the implementation pass (see "Current state and follow-up items" below)
lands. These lines are distinct from request-timing and error lines and are
intended for export to a log aggregator. The schema below is pinned now so
v3 distributed-audit tooling has a stable contract to build against.

### Schema

| Attribute               | Type   | Description                                                     |
| ----------------------- | ------ | --------------------------------------------------------------- |
| `audit`                 | bool   | Always `true`. Use this to filter audit lines from other output |
| `subject`               | string | NATS subject affected (e.g., `$KV.docs.>`, `$O.artifacts.>`)   |
| `class`                 | string | One of `ok`, `denied`, `missing`, `transient`                   |
| `kind`                  | string | One of `kv`, `os`, `stream`, `req`                              |
| `bucket_or_stream`      | string | Bucket name (KV/OS) or stream name                              |
| `key_or_object_or_seq`  | string | KV key, OS object name, or stream message sequence number       |
| `latency_ms`            | int64  | Operation duration in milliseconds                              |
| `page`                  | string | URL of the page that triggered the access, when known           |

Example (formatted for readability):

```
level=INFO msg="nats access" audit=true kind=kv bucket_or_stream=docs \
  key_or_object_or_seq=welcome subject="$KV.docs.welcome" \
  class=ok latency_ms=3 page=/wiki/welcome
```

### Current state and follow-up items

No `audit=true` lines are emitted yet. The schema above pins the target
shape; the implementation pass that adds the slog calls must match it
exactly. File locations where audit calls belong, based on the current
probe surface:

- `internal/natsclient/probe.go` -- `ProbeKV`, `ProbeOS`, `ProbeReq`
  are the natural call sites; each returns a `Class` and has the
  bucket/key/subject information needed to emit a complete audit line.
- `internal/natsclient/kv.go:33` -- `KVProbe` has duration information
  if the slog call is placed after the timed operation.
- `internal/natsclient/objstore.go:35` -- `OSProbe`, same pattern.
- `internal/natsclient/reqreply.go:50` -- `ReqProbe`, same pattern.

The `page` attribute requires the probe call sites to accept a page URL
argument (or a context value). Probe callers in `internal/server/` have
the request path available; thread it through when implementing.

## Common errors

### Silent 403 from a curl POST

If a scripted POST returns 403 with body `Forbidden` and the server log
shows `origin rejected`, the request included an `Origin` header that
doesn't match the listen address. Add `-H "Origin: http://127.0.0.1:<port>"`
to match what a same-origin browser would send.

Note that the binary intentionally accepts POST requests with *no* `Origin`
header on loopback -- most CLI HTTP clients (curl, wget, httpie) don't send
one. A browser-initiated cross-origin POST is still rejected: the
`SameSite=Strict` session cookie prevents the browser from including the
cookie at all, and `originCheck` rejects any non-empty `Origin` that
doesn't match the bound address. The two mechanisms reinforce each other;
neither alone is sufficient.

### `bind: bind host must be loopback`

Someone passed a non-loopback host or the listener tried to bind a
public interface. The binary refuses by design. Pass `-port` only;
host is hard-coded to `127.0.0.1`.

### `mount registry: mount prefix overlap: "..." and "..."`

Two prefixes in `sources.yaml` where one is a prefix of the other.
Pick non-overlapping prefixes (`/wiki/` and `/docs/` rather than
`/wiki/` and `/wiki/runbooks/`).

### `frontmatter: schemaVersion N unsupported (want 1)`

The page's frontmatter is missing or has the wrong `schemaVersion`.
Add `schemaVersion: 1` as the first field.

### `parse context "name": ...`

The JSON in `~/.config/nats/context/<name>.json` is malformed. Run
`nats context info <name>` to see what the CLI thinks of it; re-save
with `nats context save <name>`.

### Browser shows `[reconnecting]` and SSE never delivers

- Confirm `mode=` in the startup log matches what you expected
- Check `nats stream ls` (or KV/OS equivalents) to confirm the bucket
  exists from the binary's perspective (auth/account/JS-domain match)
- Hit `/_/sse?page=<page>&id=<source>` directly with `curl -N -b
  cookies.txt` — error response body usually says why

### Browser shows `[restricted]`

The user's NATS perms deny the operation. Check
[docs/SECURITY.md](SECURITY.md) for the recommended allow-list. The
binary itself can't tell you what's missing — only the NATS server
knows.

### Browser shows `[unavailable]`

The bucket/key/object/responder does not exist. Either it hasn't been
seeded yet or the binary is connected to a different account/domain
than the one holding the data.

### `-bundle` set but bundled `sources.yaml` doesn't take effect

The `./content/` directory next to the binary is auto-resolved as the
override layer when `-content-dir` is not passed. The layered FS
priority is `override > bundle > embed`, so the override's
`sources.yaml` shadows the bundle's. The bundle's *page* content still
loads (files merge per-path), but mount configuration coming from the
bundle is masked.

If you intend to use `sources.yaml` from a `-trust-bundle-config`
bundle, either:

- run the binary from a directory without `./content/`, e.g.
  `cd /tmp && /path/to/site -bundle <bucket> -trust-bundle-config`, or
- pass `-content-dir` pointing at an empty directory.

The startup log shows `dynamic mounts loaded count=N` so you can tell
whether your expected mounts loaded.

### OS object's `Nats-Author` doesn't render in the provenance line

A4's provenance line reads from `jetstream.ObjectMeta.Metadata` (the
typed `map[string]string`), not from `nats.Header` (the raw header
map). The `nats` CLI's `-H Header:Value` flag populates raw headers
only; there is no CLI flag for the typed `Metadata` field as of
nats.go v1.51.0.

To publish an object with author metadata that the portal will surface:

```go
store.Put(ctx, jetstream.ObjectMeta{
    Name:     "manual.pdf",
    Metadata: map[string]string{"Nats-Author": "alice"},
}, body)
```

The mount-level `publishedBy` field in `sources.yaml` is the
CLI-friendly fallback: it shows on every entry of the mount without
needing per-object metadata.

## Hot reload

When `-content-dir` (defaults to `./content` if present) holds a file
that overrides the embedded site, fsnotify watches it. On any save,
debounce + broadcast triggers an SSE event on `/_/reload`; open
browser tabs reload.

If reloads aren't happening:

- Confirm the override directory exists and has the file you're
  editing (the watcher only watches that directory, not the embed)
- Some editors write with atomic-rename, which may be missed on some
  filesystems; saving twice usually settles it
- Check the startup log for a watcher error

## Performance notes

- The probe budget is 2 seconds per page render. Probes run in
  parallel, but each underlying nats.go call has its own internal
  timeout (~5s) that the budget can't shorten. Slow NATS = slow first
  page render; subsequent renders use the per-launch probe cache for
  classes ok/denied. `missing` and `transient` are re-probed each
  render so you can seed a missing bucket/key without restarting.
- Mount index enumeration fetches up to `maxItems + 1` keys/objects to
  detect truncation. Buckets with millions of keys are not v1's
  intended workload — set a tight `maxItems` if you have one.
- KV watches deliver every revision; for high-write-rate keys, expect
  one SSE event per revision. There is no debouncing on the watch
  side.

## Upgrading

Versioned schemas:

- `frontmatter.schemaVersion: 1` (page YAML)
- `sources.yaml.version: 1` (mount manifest)

Both are validated strict; bumping a major version requires a code
release. Forward-compat: extra fields the parser doesn't know about
are **rejected**, not ignored — to avoid silently dropping new
features when running with an old binary.
