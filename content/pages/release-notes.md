---
schemaVersion: 1
title: Release Notes (example)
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

# Release Notes (example)

This page demonstrates every shortcode shipped in v1. With no NATS
configured, every shortcode renders a status badge. Configure NATS and
seed the buckets/subjects below to see the live versions.

## kv-text — bind to a KV value

The current published version is **{{kv-text id="notes" path="version"}}**,
last updated {{kv-text id="notes" path="updated"}}.

Seed it:

```sh
nats kv add docs
nats kv put docs release-notes '{"version":"1.4.2","updated":"2026-04-30"}'
```

## kv-show — toggle visibility on a KV-driven flag

{{kv-show id="alerts" path="active"}}**Heads up:** there is an active
service alert; details below.

Seed it:

```sh
nats kv put docs active-alert '{"active":true,"message":"Routine maintenance"}'
```

## os-link — download an Object Store object

{{os-link id="pdf" label="Download release-notes.pdf"}}

Seed it:

```sh
nats obj add artifacts
nats obj put artifacts latest.pdf ./release-notes.pdf
```

## req-form — submit a request/reply form

Search the catalog (responder must be running):

{{req-form id="search" fields="q" submit="Search"}}

Seed a responder:

```sh
nats reply catalog.search '{"hits":["a","b","c"]}'
```

## Status legend

| Badge            | Meaning                                                       |
| ---------------- | ------------------------------------------------------------- |
| `[reconnecting]` | Source classified as transient; the binary will retry.        |
| `[unavailable]`  | The KV key / OS object / responder doesn't exist (or no responder). |
| `[restricted]`   | NATS denied the read for your credentials.                    |
