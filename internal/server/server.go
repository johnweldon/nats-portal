// Package server wires the chi router, login flow, page handler, and
// reload broadcast into a single http.Handler.
package server

import (
	"context"
	"time"

	"github.com/johnweldon/nats-portal/internal/auth"
	"github.com/johnweldon/nats-portal/internal/content"
	"github.com/johnweldon/nats-portal/internal/mounts"
	"github.com/johnweldon/nats-portal/internal/natsclient"
	"github.com/johnweldon/nats-portal/internal/render"
)

// probeBudget caps how long the parallel probe pass holds up a render.
// Sources that don't classify in time render as transient (reconnecting
// badge); the next request will try again.
const probeBudget = 2 * time.Second

// Server holds the long-lived dependencies.
type Server struct {
	Layered  *content.Layered
	Watcher  *content.Watcher
	Renderer *render.Renderer
	Session  *auth.Session
	NATS     *natsclient.Client     // may be nil-Available (offline)
	Probe    *natsclient.ProbeCache // never nil; created at startup
	Mounts   *mounts.Registry       // may be nil (no sources.yaml)
	ListenAt string                 // host:port the binary actually bound (for Origin checks)
}

// classify probes every Source declared in the page's frontmatter and
// returns a class map keyed by source id. Offline (no NATS) and
// nil-Probe both yield an empty map, which the renderer treats as "all
// sources transient" and emits status badges.
//
// Production wiring around probeAll: looks up each source kind in the
// natsclient probe cache. The cache holds ok/denied/missing across
// renders; transient is re-probed every time.
func (s *Server) classify(ctx context.Context, source []byte) render.Classes {
	if s.NATS == nil || !s.NATS.Available() || s.Probe == nil {
		return render.Classes{}
	}
	fmBytes, _, err := render.SplitFrontmatter(source)
	if err != nil {
		return render.Classes{}
	}
	fm, err := render.Parse(fmBytes)
	if err != nil || fm == nil || len(fm.Live) == 0 {
		return render.Classes{}
	}
	return probeAll(ctx, fm.Live, probeBudget, func(c context.Context, src render.Source) natsclient.Class {
		switch {
		case src.KV != nil:
			return s.Probe.ProbeKV(c, s.NATS, src.KV.Bucket, src.KV.Key)
		case src.OS != nil:
			return s.Probe.ProbeOS(c, s.NATS, src.OS.Bucket, src.OS.Object)
		case src.Req != nil:
			return s.Probe.ProbeReq(c, s.NATS, src.Req.Subject)
		}
		return natsclient.ClassTransient
	})
}

// probeAll runs probe in parallel for each source and returns a class
// map keyed by source id. The wall-clock budget bounds total wait;
// sources that don't classify in time are omitted (the renderer
// treats absence as ClassTransient).
//
// The underlying nats.go calls have their own internal timeouts and
// don't accept a ctx, so this budget bounds the time the HTTP handler
// waits for results, not the lifetime of the probe goroutines (those
// continue in the background until nats.go itself times out and
// either succeed-but-discarded or write into the buffered results
// channel that nobody reads).
func probeAll(
	ctx context.Context,
	sources []render.Source,
	budget time.Duration,
	probe func(context.Context, render.Source) natsclient.Class,
) render.Classes {
	type result struct {
		id  string
		cls natsclient.Class
	}
	results := make(chan result, len(sources))
	for _, src := range sources {
		go func(src render.Source) {
			results <- result{id: src.ID, cls: probe(ctx, src)}
		}(src)
	}
	deadline := time.NewTimer(budget)
	defer deadline.Stop()
	out := make(render.Classes, len(sources))
	for range sources {
		select {
		case r := <-results:
			out[r.id] = r.cls
		case <-deadline.C:
			return out
		case <-ctx.Done():
			return out
		}
	}
	return out
}
