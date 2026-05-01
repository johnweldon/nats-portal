// Package server wires the chi router, login flow, page handler, and
// reload broadcast into a single http.Handler.
package server

import (
	"context"
	"time"

	"github.com/johnweldon/nats-portal/internal/auth"
	"github.com/johnweldon/nats-portal/internal/content"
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
	ListenAt string                 // host:port the binary actually bound (for Origin checks)
}

// classify probes every Source declared in the page's frontmatter and
// returns a class map keyed by source id. Offline (no NATS) and
// nil-Probe both yield an empty map, which the renderer treats as "all
// sources transient" and emits status badges.
//
// Probes run in parallel goroutines with an overall wall-clock budget.
// Sources that don't classify within the budget are reported as
// ClassTransient — the page renders, the user sees a "reconnecting"
// badge, and the next render re-probes (transient is never cached).
// The underlying nats.go calls have their own internal timeouts and
// don't accept a ctx, so the budget bounds aggregate wait, not each
// individual call.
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

	type result struct {
		id  string
		cls natsclient.Class
	}
	results := make(chan result, len(fm.Live))
	for _, src := range fm.Live {
		go func(src render.Source) {
			var cls natsclient.Class
			switch {
			case src.KV != nil:
				cls = s.Probe.ProbeKV(ctx, s.NATS, src.KV.Bucket, src.KV.Key)
			case src.OS != nil:
				cls = s.Probe.ProbeOS(ctx, s.NATS, src.OS.Bucket, src.OS.Object)
			case src.Req != nil:
				cls = s.Probe.ProbeReq(ctx, s.NATS, src.Req.Subject)
			default:
				cls = natsclient.ClassTransient
			}
			results <- result{id: src.ID, cls: cls}
		}(src)
	}

	deadline := time.After(probeBudget)
	out := make(render.Classes, len(fm.Live))
	for range fm.Live {
		select {
		case r := <-results:
			out[r.id] = r.cls
		case <-deadline:
			// Budget exhausted; remaining sources stay un-set.
			// classFor() in the renderer treats absence as transient.
			return out
		case <-ctx.Done():
			return out
		}
	}
	return out
}
