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

## Common errors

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
