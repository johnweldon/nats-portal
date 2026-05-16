# Authoring

A page is a markdown file under `pages/` (in the embedded site, in the
`./content/` override directory, or both — overrides win). The URL is
the file path minus the `.md` extension; `index.md` serves as the
parent directory's index.

| Markdown file              | URL              |
| -------------------------- | ---------------- |
| `pages/index.md`           | `/`              |
| `pages/release-notes.md`   | `/release-notes` |
| `pages/wiki/runbook.md`    | `/wiki/runbook`  |
| `pages/wiki/index.md`      | `/wiki`          |

## Frontmatter

Every page begins with a YAML frontmatter block delimited by `---`.

```yaml
---
schemaVersion: 1
title: Latest Release
live:
  - id: notes
    kv:
      bucket: docs
      key: release-notes
  - id: pdf
    os:
      bucket: artifacts
      object: latest.pdf
  - id: search
    req:
      subject: catalog.search
      timeout: 2s
---
```

| Field           | Required | Notes                                                       |
| --------------- | -------- | ----------------------------------------------------------- |
| `schemaVersion` | yes      | Must be `1`                                                 |
| `title`         | no       | Used in the `<title>` tag; falls back to URL path           |
| `live`          | no       | List of NATS sources the page can bind to (see below)       |

### `live` source kinds

| Kind     | Required fields    | Optional fields                                       |
| -------- | ------------------ | ----------------------------------------------------- |
| `kv`     | `bucket`, `key`    | `watch` (default true)                                |
| `os`     | `bucket`, `object` | `onChange` (`ignore` or `notify`, default `notify`)   |
| `req`    | `subject`          | `timeout` (e.g. `2s`; default 2s)                     |
| `stream` | `name`             | `filter` (subject filter)                             |

Each source has a stable `id`; shortcodes reference sources by `id`.
IDs must be unique on a page. A source declares **exactly one** of
`kv` / `os` / `req` / `stream`.

## Shortcodes

Shortcodes are the only way page content interacts with NATS. The
sanitizer strips every `data-*` attribute and `on*` event handler from
author-supplied HTML; only renderer-emitted shortcode output survives.

There are two shortcode forms:

- **Inline:** `{{name attr="value" attr2=value2}}` — self-contained, no body.
- **Block:** `{{name attr="value"}}body content{{/name}}` — wraps a markdown body.

| Shortcode  | Form   | Purpose                                        | Required attrs    | Source kind |
| ---------- | ------ | ---------------------------------------------- | ----------------- | ----------- |
| `kv-text`  | inline | Bind a span's text to a KV value               | `id`              | `kv`        |
| `os-link`  | inline | Render a download link to an OS object         | `id`              | `os`        |
| `req-form` | inline | Render a form that POSTs to a NATS subject     | `id`, `fields`    | `req`       |
| `kv-show`  | block  | Show/hide a markdown body based on a KV value  | `id`              | `kv`        |

### kv-text

Display the live value of a KV key, optionally extracting a JSON path.

```markdown
The latest version is **{{kv-text id="notes" path="version"}}**,
last updated {{kv-text id="notes" path="updated"}}.
```

If the KV value parses as JSON, `path` does dotted-path lookup
(`updated`, `summary.text`). Otherwise the whole value is shown as
text. Without `path`, the entire raw value is shown.

### os-link

Render a download anchor to an OS object. The `label` attribute
overrides the visible link text (defaults to the object name).

```markdown
{{os-link id="pdf" label="Download release-notes.pdf"}}
```

URLs are constructed as `/_/dl?page=<urlpath>&id=<source-id>`. The
download handler re-validates `(page, id)` against the page's
frontmatter at request time, so an `id` not declared on the page
returns 404.

### req-form

Render a tiny form that issues a request to a NATS subject. `fields`
is a comma-separated list of input names. `submit` overrides the button
label.

```markdown
Search the catalog: {{req-form id="search" fields="q" submit="Search"}}
```

The form POSTs to `/_/req?page=<urlpath>&id=<source-id>` with the input
values as JSON; the responder's reply is rendered into the page.

### kv-show

Show or hide a block of markdown content based on whether a KV key has a
truthy value. The body is any valid markdown; it is rendered to HTML and
wrapped in a `<span>` that the Datastar signal layer toggles.

```markdown
{{kv-show id="notes"}}
This block is visible when the **notes** KV key contains a truthy value.

It can contain any markdown: lists, code, links.
{{/kv-show}}
```

The rendered output is a `<span data-show="$notes">...</span>`. When the
KV value is falsy (empty string, `"false"`, `"0"`, or `null`), the span
is hidden via CSS. When the value is truthy, it is visible.

A page with `kv-show` requires a `kv` source declared in `live:`:

```yaml
live:
  - id: notes
    kv:
      bucket: docs
      key: release-notes
```

Unlike inline shortcodes, the block opener and closer must be paired. A
missing closer, mismatched pair, or unknown `id` fails closed and emits
an HTML comment (`<!-- unknown block source: notes -->`). Nested
`kv-show` blocks are not supported; the inner opener is treated as
literal text in the outer body.

Block shortcodes inside fenced code blocks or inline backtick spans are
preserved literally, so documentation examples like:

```markdown
`{{kv-show id="notes"}}body{{/kv-show}}`
```

render as text, not as a live shortcode.

## Status badges

When the source's classification isn't `ok`, the shortcode emits a
status badge instead of a binding:

| Class         | Cause                                                       | Badge label    |
| ------------- | ----------------------------------------------------------- | -------------- |
| `denied`      | NATS denied the operation for the user's perms              | `[restricted]` |
| `missing`     | KV key absent / OS object not found / no responders         | `[unavailable]`|
| `transient`   | Conn reconnecting, NATS not configured, or probe budget hit | `[reconnecting]` |

This gives readers an explicit signal about why a binding isn't live.

## Authoring loop

1. Run `./site init ./content` to extract the default site to disk,
   or just create your own `./content/pages/` tree.
2. Run `./site -port 0` and open the printed URL.
3. Edit a page; save. The browser tab reloads automatically (via
   fsnotify + an `/_/reload` SSE).
4. To exercise live data, point at a NATS server (`-context my-nats`
   or `-server nats://...`) and seed a KV bucket.

## Do / don't

**Do**

- Keep `id` values short and stable (`notes`, `pdf`, `search`); they
  appear in URLs and Datastar-style bindings.
- Use `path` to extract JSON fields for `kv-text` rather than storing
  pre-formatted strings in KV.
- Use `os-link` with a `label` that describes the file, not just its
  filename.

**Don't**

- Inject `<script>`, `<iframe>`, or `data-on-*` attributes — the
  sanitizer strips them.
- Reference an `id` that isn't declared in `live:` — the shortcode
  fails closed and renders a comment with the error.
- Leave a block shortcode opener (`{{kv-show ...}}`) without its
  matching closer (`{{/kv-show}}`), or vice versa — the mismatched
  token fails closed and emits a comment.
- Put secrets in markdown thinking the sanitizer will redact them —
  it won't. Anything you write is rendered verbatim into HTML.
