# Federation

This document codifies the naming, metadata, and subject conventions
for federated read-only sharing with `nats-portal`. These conventions
are stable decisions that anchor the v2 work (bundle pull, stream mounts,
OS Metadata). They are conventions only -- enforcement is via NATS server
permissions, not the binary.

## Overview

`nats-portal` is local-first: each user runs their own binary against a
NATS substrate. Federation means multiple independent users point their
binaries at a shared NATS server (or cluster), and each sees the union of
what their credentials permit. There is no central portal process, no
shared browser session, and no automatic peer discovery.

The publisher side is entirely external. Publishing means writing to NATS
KV, Object Store, or a stream using standard NATS tooling (`nats kv put`,
`nats obj put`, application code). `nats-portal` never writes to NATS.

See [docs/SECURITY.md](SECURITY.md) for the trust model and recommended
NATS permissions for readers and publishers.

## Bucket naming

Use these prefixes when publishing content intended for federation. They
are conventions, not enforced by the binary -- you can use any bucket name
and configure it in `sources.yaml`. The prefixes provide recognizable
namespacing for shared buckets on multi-tenant servers.

| Prefix              | Kind             | Purpose                                          |
| ------------------- | ---------------- | ------------------------------------------------ |
| `site-<slug>`       | KV bucket        | Page content; each key is a markdown page        |
| `assets-<slug>`     | Object Store     | Downloads; each object is a file served verbatim |
| `feed-<slug>`       | Stream (planned) | Time-ordered messages-as-pages (A3, not in v1)   |

`<slug>` should be short, lowercase, and URL-safe (`[a-z0-9-]+`). Example:
`site-handbook`, `assets-handbook`, `feed-changelog`.

### Rationale

Separate bucket kinds because the authorization subjects differ:

- KV: `$KV.<bucket>.>` for reads; JetStream consumer API for watches
- Object Store: `$O.<bucket>.>` for reads
- Stream (future): `$JS.API.CONSUMER.CREATE.<stream>.>` for pull consumers

Keeping them in separate buckets lets an operator grant read access to page
content without also granting access to binary assets, or vice versa.

## Message header conventions

These headers carry provenance metadata. They are written by the publisher
and read by the portal when the platform exposes them. For Object Store,
these headers are stored in `ObjectMeta.Metadata` (surfaced by A4). For KV,
nats.go v1 does not expose per-entry user headers; KV provenance relies on
the optional static `publishedBy` field in `sources.yaml` until a future
nats.go release changes this.

| Header               | Who sets it | Meaning                                             |
| -------------------- | ----------- | --------------------------------------------------- |
| `Nats-Author`        | Publisher   | Human name or NKey public key of the content author |
| `Nats-Title`         | Publisher   | Human-readable title for the object or message      |
| `Nats-Content-Type`  | Publisher   | MIME type of the payload (e.g. `text/markdown`)     |

These are conventions for v2. v3 may add NKey-signed provenance on top of
them; the header names are chosen to avoid collision with standard NATS
internal headers (`Nats-Sequence`, `Nats-Time-Stamp`, etc.).

When writing to Object Store:

```sh
nats obj put assets-handbook ./guide.pdf \
  --metadata Nats-Author=alice \
  --metadata Nats-Title="Operator Guide" \
  --metadata Nats-Content-Type="application/pdf"
```

When publishing to a stream (planned, A3):

```sh
nats pub feed.changelog '# v1.4 released ...' \
  -H Nats-Author:alice \
  -H Nats-Title:"v1.4 Release Notes" \
  -H Content-Type:text/markdown
```

## KV mount layout

A `site-<slug>` KV bucket maps keys to pages. Recommended key layout:

| KV key                        | Rendered URL (with `prefix: /wiki/`) |
| ----------------------------- | ------------------------------------ |
| `index`                       | `/wiki/`                             |
| `getting-started`             | `/wiki/getting-started`              |
| `ops/deploy`                  | `/wiki/ops/deploy`                   |
| `ops/runbooks/failover`       | `/wiki/ops/runbooks/failover`        |

Use `keyToPath: identity` (default) when keys contain `/`. Use
`keyToPath: dot-to-slash` when keys use `.` as a separator (e.g.
`ops.runbooks.failover`).

A minimal `sources.yaml` mounting a shared site:

```yaml
version: 1
mounts:
  - prefix: /handbook/
    kv:
      bucket: site-handbook
      indexTitle: Handbook
```

See [docs/SOURCES.md](SOURCES.md) for the full schema.

## Object Store mount layout

An `assets-<slug>` Object Store bucket maps object names to downloads.
Object names should be path-safe (`[a-zA-Z0-9._/-]+`).

```yaml
version: 1
mounts:
  - prefix: /downloads/
    os:
      bucket: assets-handbook
      objectAllow: '^[a-zA-Z0-9._/-]+$'
      indexTitle: Downloads
```

Visitors to `/downloads/` see the index of available files. Each file
streams directly from Object Store using the user's NATS credentials.

## Stream mount layout (planned)

Stream mounts are planned for A3. The naming convention (`feed-<slug>`)
and headers (`Nats-Author`, `Nats-Title`, `Content-Type`) are defined
here so publishers can begin populating streams before the mount type
lands. When A3 ships, a stream mount entry in `sources.yaml` will look
like:

```yaml
# planned; not valid in v1
mounts:
  - prefix: /changelog/
    stream:
      name: feed-changelog
      orderBy: published
      limit: 50
      indexTitle: Changelog
```

Each message becomes a page at `/<prefix>/seq-<N>`. The `Content-Type`
header determines rendering: `text/markdown` renders as markdown,
anything else renders as preformatted text. The `Nats-Author` and
`Nats-Title` headers appear in a provenance line under the page title.

## Subject layout for discovery (future)

v2 does not implement publisher discovery. The sketch below is a
forward-compat reservation so a future discovery stream can be added
without a naming collision.

Proposed convention (not implemented):

| Subject                        | Meaning                                                 |
| ------------------------------ | ------------------------------------------------------- |
| `portal.discover.site.<slug>`  | A publisher announcing a `site-<slug>` KV bucket        |
| `portal.discover.assets.<slug>`| A publisher announcing an `assets-<slug>` OS bucket     |
| `portal.discover.feed.<slug>`  | A publisher announcing a `feed-<slug>` stream           |

A future discovery-aware portal could subscribe to `portal.discover.>`
on a durable pull consumer and present a "Available from this server"
index. v2 does not build this; publishers and readers coordinate
out-of-band (share a `sources.yaml` snippet, a link, a config file).

## How to publish a site

Publishing is three steps: create the buckets, write the content, and
share a `sources.yaml` snippet with readers.

**1. Create the buckets**

```sh
nats kv add site-handbook
nats obj add assets-handbook
```

Grant readers access to `$KV.site-handbook.>` and `$O.assets-handbook.>`
via your NATS operator's user/account configuration. See
[docs/SECURITY.md](SECURITY.md) for recommended permission sets.

**2. Write content**

```sh
# Pages
nats kv put site-handbook index '# Handbook'
nats kv put site-handbook ops/deploy '# How to deploy'

# Downloads
nats obj put assets-handbook ./guide.pdf \
  --metadata Nats-Author=alice \
  --metadata Nats-Content-Type="application/pdf"
```

**3. Share a sources.yaml snippet**

Give readers the NATS server URL, a creds file (or tell them to connect
via their existing context), and the `sources.yaml` entries for your
mounts. They drop those entries into their own `sources.yaml` and restart
their binary.

A2 (bundle pull, planned) will formalize a bundle distribution channel:
a publisher packages content with `./site init`, tars it up, and pushes
it to an Object Store bucket. Readers run `./site -bundle <bucket>` to
pull and unpack it automatically. The bundle workflow specifics will be
documented in `docs/USAGE.md` when A2 ships.

## Static attribution

When per-item headers are not available (e.g. KV in v1), a mount-level
static attribution string can be set via the optional `publishedBy` field
on a mount. This field is defined in A2/B2; it is a documentation-only
reservation here.

```yaml
mounts:
  - prefix: /handbook/
    kv:
      bucket: site-handbook
    publishedBy: alice@example.com   # rendered in provenance line (B2)
```

## v2 non-goals

These are explicitly out of scope for v2. Future sessions should not add
them without a new planning decision.

| Non-goal                         | Reason                                                                     |
| -------------------------------- | -------------------------------------------------------------------------- |
| Automatic publisher discovery    | Requires a discovery stream and coordination protocol not designed yet     |
| Cross-account JWT delegation     | Adds nats.go/jwt/v2 dependency; deferred to v3                            |
| Central federation registry      | Antithetical to local-first; no single point of coordination in v2        |
| Portal writes to NATS            | Binary is read-only by design; publishing is an external concern          |
| NKey signing and verification    | NATS server perms are the authority in v2; signed assets are v3+          |
| Multi-tenant browser auth        | Each user runs their own binary with their own creds; no shared sessions  |
| Union mounts across KV buckets   | Collision-handling semantics not yet decided; deferred to v3              |
| Public read-only to non-NATS browsers | Requires a proxy auth layer that is outside this project's scope   |

## Cross-references

| Document                            | What it covers                                              |
| ----------------------------------- | ----------------------------------------------------------- |
| [docs/SOURCES.md](SOURCES.md)       | `sources.yaml` schema; KV and OS mount configuration        |
| [docs/SECURITY.md](SECURITY.md)     | Threat model; trust boundaries; recommended NATS permissions|
| [docs/OPERATIONS.md](OPERATIONS.md) | Audit log; troubleshooting; common errors                   |
| [docs/AUTHORING.md](AUTHORING.md)   | Page frontmatter; shortcodes; authoring loop                |
