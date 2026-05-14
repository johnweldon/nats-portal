# Security

## Threat model

**The protected asset:** the user's NATS credentials (held only in the
binary's process memory, never written to disk).

**The trust boundary:** the binary holds the user's NATS creds and acts
on the user's behalf. NATS-server-enforced perms are the canonical
authority for what the user can read; the binary's job is to not
*expand* that authority.

**In scope (the binary protects against):**

- Cross-origin requests stealing the session cookie (mitigated by
  `SameSite=Strict` + same-origin POST origin check)
- Malicious markdown content (KV writers, override-dir writers)
  injecting reactive bindings via `<script>` or `data-on-*` (sanitizer)
- Path traversal via attacker-written KV keys (`keyAllow` regex + `..`
  rejection)
- Replay of the printed login URL after first use (single-use token)
- Network attacker observing the loopback port (binary refuses to bind
  any non-loopback interface)

**Out of scope (you must trust):**

- Other processes running as your user on the same machine. They can
  read the binary's memory and steal the cookie or NATS creds. This is
  inherent to a local-first tool.
- Browser extensions. They can read the DOM and capture session
  cookies marked HttpOnly via the extension API.
- The NATS server itself. The binary trusts what NATS-server returns
  for the user's queries.

## Trust boundaries

```
┌─────────────────────────────────────────────────────────────────────┐
│  Browser (untrusted bytes from NATS get rendered HERE)              │
│                                                                     │
│   ▲ HttpOnly+SameSite=Strict cookie, strict CSP                     │
│   │                                                                 │
└───┼─────────────────────────────────────────────────────────────────┘
    │
    ▼ loopback only (127.0.0.1)
┌─────────────────────────────────────────────────────────────────────┐
│  binary (single user; the user's NATS creds live here)              │
│                                                                     │
│   sanitize author markdown ─── stripped data-* / on* / scripts      │
│   shortcodes ─── trusted, can emit data-* (placeholder pattern)     │
│   probe results ─── advisory only; SSE handler re-validates         │
│                                                                     │
│   ▲ user's JWT/nkey/userpass/token                                  │
│   │                                                                 │
└───┼─────────────────────────────────────────────────────────────────┘
    │
    ▼ TLS to NATS (or plaintext if you really want)
┌─────────────────────────────────────────────────────────────────────┐
│  NATS server (the canonical authority for read/write perms)         │
└─────────────────────────────────────────────────────────────────────┘
```

## Sanitization

Author markdown is processed by:

1. Frontmatter is parsed and validated (strict-decode rejects unknown
   fields).
2. Body is scanned for shortcodes; each match is replaced with an HTML
   comment placeholder containing a per-render unguessable salt. The
   shortcode-emitted HTML (which contains `data-*` attributes for live
   bindings) is held in a sidecar map.
3. The body (now containing comment placeholders, not shortcode
   output) goes through goldmark with `WithUnsafe()` — raw HTML
   passes through.
4. The result is sanitized by bluemonday's UGC policy plus an explicit
   allowance for HTML comments. UGC policy strips every `data-*` and
   `on*` attribute, every `<script>` / `<iframe>` / `<style>` tag.
5. Comment placeholders are then replaced with the trusted
   shortcode-emitted HTML from step 2.

**The result:** author markdown can never produce a `data-*` or `on*`
attribute in the final HTML. Only renderer-controlled shortcodes can.
Author content cannot forge a placeholder because the salt is
per-render random.

This is why `kv-text id="x"` from a shortcode produces a working
binding, but `<span data-text="$x">x</span>` written verbatim in
markdown gets stripped to `<span>x</span>`.

## Recommended NATS permissions

For a typical "read-only wiki" user, with KV bucket `wiki` mounted
at `/wiki/`:

```sh
# operator + account (one-time setup)
nsc add operator --generate-signing-key --sys --name MyOp
nsc add account --name MyAcct
nsc edit account --js-mem-storage 256M --js-disk-storage 1G

# user with read-only access to the wiki bucket
nsc add user --account MyAcct --name wiki-reader \
  --allow-pubsub '$KV.wiki.>' \
  --allow-pubsub '$JS.API.STREAM.INFO.KV_wiki' \
  --allow-pubsub '$JS.API.CONSUMER.CREATE.KV_wiki.>' \
  --allow-pubsub '$JS.API.CONSUMER.MSG.NEXT.KV_wiki.>' \
  --allow-pubsub '$JS.API.STREAM.LIST'

# generate a creds file the binary can use
nsc generate creds --account MyAcct --name wiki-reader > ./wiki-reader.creds

./site -creds ./wiki-reader.creds -server nats://your-nats:4222 -port 0
```

For an Object Store bucket `documents`, add publishes/subscribes on
`$O.documents.>` and the corresponding `$JS.API.*` subjects.

For request/reply, allow publish on the subject and subscribe on the
reply inbox prefix (`_INBOX.>` by default).

The exact allow lists vary with NATS version and JetStream domain; the
shipped `nats reply` and `nats kv` CLI commands print the required
subjects when run with `-debug`.

## Status class semantics

| Class         | What it tells the user                                  | Why it doesn't cache (when not cached) |
| ------------- | ------------------------------------------------------- | ----------------------------------- |
| `ok`          | The probe succeeded; SSE/download/req will work         | Cached for the launch               |
| `denied`      | Your NATS perms reject this source                      | Cached for the launch               |
| `missing`     | The bucket/key/object/responder does not exist          | **Never cached**; re-probed each render (so you can seed the bucket and reload) |
| `transient`   | I/O error, conn reconnecting, or probe budget exceeded  | **Never cached**; re-probed each request |

`transient` is intentionally never cached: a transient state today
might be `ok` in five seconds when the connection re-establishes.

## Reporting issues

Please don't open public issues for security-relevant findings —
contact the project maintainers privately first. Standard responsible
disclosure expectations apply.
