## nats-portal

A single-binary, local-first hypermedia portal. Run it on your machine,
open the printed URL, and read markdown pages — embedded in the binary,
optionally enriched with live data from a NATS backend that the binary
connects to using *your* NATS credentials.

There is no privileged service account in the binary. Every NATS access
is authorized as the user, so what you see is exactly what your NATS
JWT/perms allow.

### Quick start

```sh
make build
./site -port 0
```

The binary prints something like:

```
open this URL in your browser:
  http://127.0.0.1:54321/_/login#9f3a...
```

Open it. The login fragment is exchanged for a HttpOnly+SameSite=Strict
session cookie on first load; subsequent requests carry the cookie. The
URL is single-use — a re-open after the exchange returns 401.

### Adding NATS

```sh
./site -context my-nats             # NATS CLI context
# OR
./site -creds ~/.nkeys/me.creds -server nats://host:4222
# OR
./site -user alice -password s3cret -server nats://host:4222
```

See **[docs/USAGE.md](docs/USAGE.md)** for the full flag set and
auth-mode selection rules. Pages declaring `live:` sources will then
get live data; without NATS they render `[reconnecting]` badges and the
rest of the site keeps working.

### Try it interactively

```sh
make dev-nats     # in one terminal: starts a local nats-server -js
./site -server nats://127.0.0.1:4222 -port 0
# in another terminal:
nats kv add docs
nats kv put docs release-notes '{"version":"1.4.2","updated":"now"}'
```

Visit `/release-notes` and watch the kv-text bindings update live.

### Authoring your own pages

Drop a `./content/` directory next to the binary; it overrides the
embedded site file-by-file. Edits are picked up immediately via fsnotify
and the open browser tab reloads automatically.

See **[docs/AUTHORING.md](docs/AUTHORING.md)** for the frontmatter
schema and shortcode reference.

### Documentation

| Path                                           | What it covers                                          |
| ---------------------------------------------- | ------------------------------------------------------- |
| [docs/USAGE.md](docs/USAGE.md)                 | CLI reference, env vars, exit codes, auth modes         |
| [docs/AUTHORING.md](docs/AUTHORING.md)         | Frontmatter schema, every shortcode with example        |
| [docs/SOURCES.md](docs/SOURCES.md)             | `sources.yaml` schema, KV/OS mounts                    |
| [docs/SECURITY.md](docs/SECURITY.md)           | Threat model, trust boundaries, recommended NATS perms  |
| [docs/OPERATIONS.md](docs/OPERATIONS.md)       | Audit log fields, troubleshooting, common errors        |
| [docs/FEDERATION.md](docs/FEDERATION.md)       | Bucket naming, header conventions, v2 non-goals         |

### Project status

v1 ships with: static markdown pages, frontmatter `live:` over KV / OS
/ req-reply, shortcodes (`kv-text`, `os-link`, `req-form`),
SSE-driven KV updates, OS downloads, request/reply form submission,
dynamic mounts (KV-as-pages, OS-as-downloads), generated index pages
with strict key allow-listing, hot reload via fsnotify, single-binary
distribution with no `nats-server` linked at runtime.

Deferred to v2: stream mounts, OS-bundle pull, `onChange: reload`,
`keyToPath` DSL beyond identity/dot-to-slash. See `TODO.md` for the
full v2 breakdown.
