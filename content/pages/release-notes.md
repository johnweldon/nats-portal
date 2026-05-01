---
schemaVersion: 1
title: Demo — every shortcode
live:
  - id: notes
    kv:
      bucket: docs
      key: release-notes
  - id: alerts
    kv:
      bucket: docs
      key: active-alert
  - id: pdf
    os:
      bucket: artifacts
      object: latest.pdf
  - id: search
    req:
      subject: catalog.search
      timeout: 2s
---

# Demo — every shortcode

> **This is the example page** that demonstrates v1's shortcodes. The
> badges you see below are **not errors** — they're the binary
> reporting which sources aren't connected yet, exactly as it would
> in a real deployment.

## How to read the badges

| Badge            | What it means                                                  |
| ---------------- | -------------------------------------------------------------- |
| `[reconnecting]` | NATS isn't configured (or the binary is still establishing the connection). All four shortcodes show this when you run `./site` without `-creds` / `-server` / `-context`. |
| `[unavailable]`  | NATS is connected, but the bucket/key/object/subject doesn't exist. Run the seed commands below. |
| `[restricted]`   | NATS is connected, but your credentials don't have read access on the named bucket/subject. |

To make the bindings *go live*, run one of the seed sections below
against the NATS server the binary is connected to.

## kv-text — bind a span to a KV value

The current published version is **{{kv-text id="notes" path="version"}}**,
last updated {{kv-text id="notes" path="updated"}}.

```sh
nats kv add docs
nats kv put docs release-notes '{"version":"1.4.2","updated":"2026-04-30"}'
```

After running this, refresh the page; the badge becomes the live
version, and any subsequent `nats kv put docs release-notes ...` will
update the page in real time over SSE.

## kv-show — toggle visibility from a KV signal

{{kv-show id="alerts" path="active"}}**Heads up:** there's an active
service alert.

```sh
nats kv put docs active-alert '{"active":true,"message":"Routine maintenance"}'
```

## os-link — download an Object Store object

{{os-link id="pdf" label="Download release-notes.pdf"}}

```sh
nats obj add artifacts
nats obj put artifacts latest.pdf ./release-notes.pdf
```

## req-form — submit a request/reply form

Search the catalog:

{{req-form id="search" fields="q" submit="Search"}}

```sh
nats reply catalog.search '{"hits":["a","b","c"]}'
```

---

See [docs/AUTHORING.md](https://github.com/johnweldon/nats-portal/blob/main/docs/AUTHORING.md)
for the full frontmatter schema and shortcode reference. The page you're
reading right now lives at `content/pages/release-notes.md` in the
embedded site.
