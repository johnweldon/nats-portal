---
schemaVersion: 1
title: About nats-portal
---

# About nats-portal

`nats-portal` is a single-binary local-first hypermedia portal. You run
it on your machine, point your browser at the printed URL, and read
markdown pages — embedded in the binary, optionally enriched with live
data from a NATS backend that the binary connects to using *your* NATS
credentials.

## How it's wired

```
   browser  ── http://127.0.0.1:<port>  ──┐
                                          │
                  ┌───────────────────────┘
                  ▼
            ┌──────────┐    layered FS    ┌─────────────┐
            │  binary  ├──────────────────┤  ./content/ │
            │          │   override-then- ├─────────────┤
            │          │   embed.FS       │  embed.FS   │
            └────┬─────┘                  └─────────────┘
                 │
                 │  (your NATS creds)
                 ▼
            ┌──────────┐
            │  NATS    │  KV, Object Store, req/reply
            │  server  │
            └──────────┘
```

Every NATS access uses the credentials *you* supplied at launch — there
is no privileged service account in the binary. When NATS denies an
operation, the page degrades gracefully to a status badge and the rest
of the site keeps working.

## Trust model in one paragraph

Author markdown is sanitized: script tags, `data-*` attributes, and
inline event handlers are stripped before rendering. Reactivity is
introduced only through *renderer-emitted shortcodes* whose output
bypasses the sanitizer via per-render unguessable placeholders. This
means a malicious KV writer can't turn a stored page into a code
execution surface in your browser, even if they control the bucket.

## Authoring your own pages

The short version of the workflow:

1. Run the binary's `init` subcommand to extract this default site to
   disk (when implemented), or just create your own `./content/pages/`
   tree alongside the binary.
2. Edit any `.md` file under `pages/`. The layered FS picks up
   overrides automatically, with fsnotify-driven hot reload — your
   open browser tab refreshes when you save.
3. To bind page content to NATS data, declare sources in the page's
   YAML frontmatter under `live:` and reference each source by `id`
   from a shortcode. Two shortcodes ship in v1: one binds an inline
   span to a KV value, and one renders a download link to an Object
   Store object. See the [demo page](/release-notes) for working
   examples plus the seed commands you can run to make them live.

For the full schema, shortcode reference, and do/don't list, see
**`docs/AUTHORING.md`** in the repository.

## Configuring dynamic mounts

To expose a whole NATS KV bucket as a tree of pages, or an Object
Store bucket as a downloads index, drop a `content/sources.yaml` next
to your pages. The schema and worked examples live in
**`docs/SOURCES.md`** in the repository.
