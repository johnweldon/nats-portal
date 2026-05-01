# Usage

## Subcommands

```
./site                    # serve (default)
./site init [./content]   # extract embed.FS to disk for editing
```

## Serve flags

| Flag             | Default       | Purpose                                                      |
| ---------------- | ------------- | ------------------------------------------------------------ |
| `-port`          | `0`           | TCP port; `0` lets the OS pick an ephemeral port             |
| `-content-dir`   | `./content`   | Override directory; files here shadow the embedded site      |
| `-v`             | off           | `slog` at DEBUG (default INFO)                               |
| `-context`       | `""`          | NATS context name; loads `~/.config/nats/context/<name>.json` |
| `-server`        | `""`          | NATS server URL; overrides context url                       |
| `-creds`         | `""`          | Path to NATS user .creds file (JWT bundle)                   |
| `-nkey`          | `""`          | Path to NATS nkey seed file                                  |
| `-user`          | `""`          | NATS username (paired with `-password`)                      |
| `-password`      | `""`          | NATS password                                                |
| `-token`         | `""`          | NATS bearer token                                            |

## Environment variables

| Variable          | Effect                                                       |
| ----------------- | ------------------------------------------------------------ |
| `NATS_CONTEXT`    | Used as `-context` when the flag isn't set                   |
| `NATS_URL`        | Used as `-server` when neither context nor `-server` was set |
| `XDG_CONFIG_HOME` | Where NATS contexts are looked up (default `~/.config`)      |

## NATS auth precedence

A single connection is opened lazily on first NATS-using request. The
mode is selected as soon as the binary starts, in this order:

1. `-context <name>` (or `NATS_CONTEXT` env)
2. Explicit flags (`-creds`, `-nkey`, `-user`/`-password`, `-token`)
3. `NATS_URL` env

Within a single connection's auth options, the **strongest** credential
type wins:

| Mode         | Trigger                             |
| ------------ | ----------------------------------- |
| `creds`      | `-creds` set, or context has `creds` |
| `nkey`       | `-nkey` set, or context has `nkey`  |
| `userpass`   | `-user` + `-password` set           |
| `token`      | `-token` set                        |
| `mtls`       | Context has `cert` + `key`          |
| `anonymous`  | URL only, no credentials            |

The selected mode is logged at startup as `mode=<name>` so you can
confirm. TLS settings (`cert`/`key`/`ca`/`tls_first`) layer on top of
any auth mode.

## Exit codes

| Code | Meaning                                                    |
| ---- | ---------------------------------------------------------- |
| `0`  | Clean exit (Ctrl-C / SIGTERM / SIGINT)                     |
| `1`  | Runtime error (failed to mint session, server crash)       |
| `2`  | Config error (bad `sources.yaml`, mount overlap, bind fail, bad NATS auth file) |
| `64` | Usage error (unknown flag)                                 |

## `init` subcommand

```
./site init [target-dir] [-force]
```

Walks the embedded site and writes every file to disk under
`target-dir` (default `./content`). Refuses to write into a non-empty
target unless `-force` is passed; with `-force`, existing files in the
target are left in place and only collisions with embedded paths are
overwritten.

The result is a self-contained working copy of the default site. Run
the binary from the parent directory (or pass `-content-dir` pointing
at this tree) and the layered FS will pick up your edits via the
override path; with the watcher active, saves trigger an SSE-driven
browser reload.
