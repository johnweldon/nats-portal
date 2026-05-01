---
schemaVersion: 1
title: nats-portal
---

# nats-portal

A local-first hypermedia portal: embedded markdown pages enriched (when
configured) with live data from a NATS backend.

## What you can do

- **Read:** every page under `pages/` is markdown rendered to HTML on
  request. The default site you're reading right now is compiled into
  the binary; if you put a `./content/` directory next to the binary
  it overrides individual files.
- **Live data:** pages can declare `live:` sources (NATS KV, Object
  Store, request/reply) in their YAML frontmatter. Shortcodes in the
  body bind to those sources; the binary opens an SSE stream per
  source and updates the page as values change.
- **Dynamic mounts:** `content/sources.yaml` can mount whole NATS
  buckets as URL prefixes, so each KV key becomes a page and each OS
  object becomes a download.

## Where to go next

- [release-notes](/release-notes) — example page that exercises every
  v1 shortcode (`kv-text`, `kv-show`, `os-link`, `req-form`).
- [about](/about) — what this is, how it's wired, and a cross-link to
  the authoring guide.

When NATS is **not** configured (no `-creds`, `-server`, or
`NATS_URL`), live sources render as `[reconnecting]` badges instead of
opening live streams, and the rest of the site keeps working.
