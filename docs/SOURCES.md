# Dynamic Mounts (`sources.yaml`)

Beyond static pages under `pages/`, `nats-portal` can mount whole NATS
buckets as URL prefixes. With one entry in `content/sources.yaml`,
**every key in a KV bucket** becomes a markdown page, and **every object
in an Object Store bucket** becomes a download — gated by the user's
NATS credentials.

`sources.yaml` is optional. If absent, the binary just serves the
static pages.

## Schema

```yaml
version: 1
mounts:
  - prefix: /wiki/
    kv:
      bucket: wiki
      keyAllow: '^[a-z0-9._/-]+$'   # default
      keyToPath: dot-to-slash       # identity (default) | dot-to-slash
      indexAt: /wiki/               # default: same as prefix
      indexTitle: Wiki              # default: bucket name
      onChange: notify              # ignore | notify (default)
      maxItems: 1000                # enumeration cap, default 1000
  - prefix: /docs/
    os:
      bucket: documents
      objectAllow: '^[a-zA-Z0-9._/-]+\.pdf$'
      indexAt: /docs/
      indexTitle: Documents
      onChange: notify
      maxItems: 1000
```

| Field         | Required | Notes                                                                |
| ------------- | -------- | -------------------------------------------------------------------- |
| `version`     | yes      | Must be `1`                                                          |
| `mounts`      | yes      | Array of mount entries (may be empty)                                |
| `prefix`      | yes      | URL prefix; must start AND end with `/`; no `..`, no `//`            |
| `kv` or `os`  | exactly one | Source kind                                                       |
| `bucket`      | yes      | NATS bucket name (KV or OS)                                          |
| `keyAllow`    | no       | Regex; keys/objects that don't match are excluded from index AND return 404 on direct request |
| `objectAllow` | no       | Same as `keyAllow` for OS mounts                                     |
| `keyToPath`   | no (KV)  | `identity` (default) preserves `/`; `dot-to-slash` maps `.` ↔ `/`    |
| `indexAt`     | no       | URL where the generated index lives (default: same as `prefix`)      |
| `indexTitle`  | no       | Title for the index page (default: bucket name)                      |
| `onChange`    | no       | `ignore` or `notify` (default); `reload` is reserved for v2          |
| `maxItems`    | no       | Hard cap on enumerated items (default 1000)                          |

## URL ↔ key mapping

### KV with `keyToPath: identity` (default)

| KV key                   | URL                          |
| ------------------------ | ---------------------------- |
| `home`                   | `/<prefix>home`              |
| `wiki/runbooks/deploy`   | `/<prefix>wiki/runbooks/deploy` |

### KV with `keyToPath: dot-to-slash`

| KV key                       | URL                                |
| ---------------------------- | ---------------------------------- |
| `home`                       | `/<prefix>home`                    |
| `runbooks.deploy`            | `/<prefix>runbooks/deploy`         |
| `runbooks.deploy.staging`    | `/<prefix>runbooks/deploy/staging` |

> `dot-to-slash` is bijective only when keys do not contain `/`. Keys
> with embedded slashes are not addressable under `dot-to-slash`
> mounts.

### OS

URL maps directly to object name; `objectAllow` is the only filter.

## Examples

### Wiki: every KV key is a page

```yaml
version: 1
mounts:
  - prefix: /wiki/
    kv:
      bucket: wiki
      keyToPath: dot-to-slash
```

Seed:

```sh
nats kv add wiki
nats kv put wiki home '# Welcome'
nats kv put wiki runbooks.deploy '# How to deploy'
```

Now `GET /wiki/` lists both keys; `GET /wiki/runbooks/deploy` renders
the second value as markdown.

### Documents: a downloads index

```yaml
version: 1
mounts:
  - prefix: /docs/
    os:
      bucket: documents
      objectAllow: '\.pdf$'
```

Seed:

```sh
nats obj add documents
nats obj put documents ./handbook.pdf
# Use --name to give the object a name different from the source file:
# nats obj put documents ./local.pdf --name handbook.pdf
```

`/docs/` lists object name + size; `/docs/handbook.pdf` streams the
bytes with the correct Content-Type.

### Feed: a JetStream stream as messages-as-pages

```yaml
version: 1
mounts:
  - prefix: /feed/
    publishedBy: ops@example
    stream:
      name: FEED
      filter: 'feed.>'
      orderBy: time-desc   # time-desc (default) | time-asc | seq-desc | seq-asc
      limit: 50            # items shown on index (default 50, clamped to maxItems)
      maxItems: 1000       # hard ceiling (default 1000)
      indexAt: /feed/
      indexTitle: Feed
```

Each message in the stream renders as a page. The body is rendered as
markdown when the message header `Content-Type: text/markdown` is
present; otherwise as preformatted text inside `<pre>`.

Per-message URLs are `/<prefix>/seq-<N>` where `<N>` is the JetStream
stream sequence number. The index displays the sequence and subject
for each entry; the provenance line shows
`Stream: <name>  ·  Seq: <N>  ·  Time: <UTC>  [·  Author: <Nats-Author>]  [·  Published by: <publishedBy>]`.

Seed:

```sh
nats stream add --subjects 'feed.>' FEED
nats pub feed.hello 'Hello' -H Content-Type:text/markdown -H Nats-Author:alice
nats pub feed.update '# Update\n\nMore detail.' -H Content-Type:text/markdown
```

Same nil-classes posture as KV mounts: frontmatter `live:` declarations
inside stream message bodies render as badges only -- they cannot open
live SSE bindings.

## Security notes

- **`keyAllow`** is the gate. The default `^[a-z0-9._/-]+$` rejects
  uppercase, spaces, query/fragment delimiters, and non-ASCII. The
  binary additionally rejects any key containing `..` regardless of
  what `keyAllow` permits — defense-in-depth against custom regexes.
- **NATS perms are the real boundary.** A KV writer can put arbitrary
  markdown content into a key, including frontmatter declaring `live:`
  sources to other buckets. The renderer treats KV-mounted pages with
  `classes=nil` so any such hostile `live:` declarations render as
  `[reconnecting]` badges — they cannot open live SSE streams.
- **Mount prefix overlap is fatal at startup.** Two mounts where one
  prefix is a prefix of the other (including equal) refuse to start
  with an explicit error, preventing nondeterministic dispatch.
- **Static pages always beat dynamic mounts.** A static
  `pages/wiki/foo.md` shadows the KV key `foo` under a `/wiki/` mount.
  This means an operator-written page can override a KV-stored one of
  the same name.

## Caveats

- **`maxItems` truncation:** when a bucket has more keys/objects than
  `maxItems`, the index shows "Showing first N of M items" and the
  remaining items are *unaddressable* even by direct URL until the
  cap is raised.
- **Listing perms vs. read perms:** a user may be able to *list* keys
  but not *read* one of them. The index will include the link; the
  click-through resolves to a 403 (rendered as `[restricted]`).
