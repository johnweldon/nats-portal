## nats-portal

A single-binary Go tool that serves a hypermedia website from embedded
markdown, optionally enriched at runtime by content fetched from a NATS
backend. Each user runs their own copy locally; the binary opens a NATS
connection authenticated as that user, so the NATS server enforces every
permission boundary on subjects, KV buckets, Object Store buckets, and
stream reads.

Status: **scaffolding** — implementation in progress. See
`/Users/weldon/.claude/plans/i-have-the-essentials-typed-allen.md` for
the full plan.
