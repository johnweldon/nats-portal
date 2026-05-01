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

Author markdown is sanitized: `<script>`, `data-*` attributes, and
`on*` event handlers are stripped before rendering. Reactivity is
introduced only through *renderer-emitted shortcodes* whose output
bypasses the sanitizer via per-render unguessable placeholders. This
means a malicious KV writer can't turn a stored page into a code
execution surface in your browser, even if they control the bucket.

## Authoring your own pages

See **`docs/AUTHORING.md`** in the repository for the full frontmatter
schema and shortcode reference. The short version:

1. Run `./site init ./content` (when implemented) to extract this
   default site to disk.
2. Edit `content/pages/*.md` — the layered FS picks up your overrides
   automatically (with `fsnotify`-driven hot reload to your browser).
3. Declare NATS sources in YAML frontmatter under `live:` and reference
   them from shortcodes (`{{kv-text id="..." path="..."}}`,
   `{{os-link id="..."}}`, `{{req-form id="..." fields="..."}}`).
4. Save the file; your tab reloads.

## Configuring dynamic mounts

To expose a whole NATS KV bucket as a tree of pages, or an Object Store
bucket as a downloads index, drop a `content/sources.yaml` next to your
pages. See **`docs/SOURCES.md`** for the schema and examples.
