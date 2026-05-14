package server

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/johnweldon/nats-portal/internal/natsclient"
	"github.com/johnweldon/nats-portal/internal/render"
)

func TestProbeAllReturnsWithinBudgetOnSlowProbes(t *testing.T) {
	// Five sources where each probe sleeps for 5x the budget. probeAll
	// must return after ~budget, not after 5x that.
	const budget = 50 * time.Millisecond
	probeDuration := 5 * budget

	sources := []render.Source{
		{ID: "a", KV: &render.KVSource{Bucket: "b", Key: "k"}},
		{ID: "b", KV: &render.KVSource{Bucket: "b", Key: "k"}},
		{ID: "c", KV: &render.KVSource{Bucket: "b", Key: "k"}},
		{ID: "d", KV: &render.KVSource{Bucket: "b", Key: "k"}},
		{ID: "e", KV: &render.KVSource{Bucket: "b", Key: "k"}},
	}

	slowProbe := func(_ context.Context, _ render.Source) natsclient.Class {
		time.Sleep(probeDuration)
		return natsclient.ClassOK
	}

	start := time.Now()
	out := probeAll(context.Background(), sources, budget, slowProbe)
	elapsed := time.Since(start)

	// Allow some scheduling slack but assert we returned much faster
	// than the slow probe would have allowed.
	if elapsed > budget*3 {
		t.Errorf("probeAll took %v, want ~%v (budget violated)", elapsed, budget)
	}
	// All sources timed out -> empty map (renderer treats as transient)
	if len(out) != 0 {
		t.Errorf("expected 0 results within budget, got %d: %+v", len(out), out)
	}
}

func TestProbeAllReturnsAllResultsWhenFastEnough(t *testing.T) {
	sources := []render.Source{
		{ID: "fast1", KV: &render.KVSource{Bucket: "b", Key: "k"}},
		{ID: "fast2", OS: &render.OSSource{Bucket: "b", Object: "o"}},
		{ID: "fast3", Req: &render.ReqSource{Subject: "s"}},
	}
	fastProbe := func(_ context.Context, src render.Source) natsclient.Class {
		switch {
		case src.KV != nil:
			return natsclient.ClassOK
		case src.OS != nil:
			return natsclient.ClassDenied
		case src.Req != nil:
			return natsclient.ClassMissing
		}
		return natsclient.ClassTransient
	}

	out := probeAll(context.Background(), sources, time.Second, fastProbe)
	want := render.Classes{
		"fast1": natsclient.ClassOK,
		"fast2": natsclient.ClassDenied,
		"fast3": natsclient.ClassMissing,
	}
	for id, w := range want {
		if got := out[id]; got != w {
			t.Errorf("out[%q] = %q, want %q", id, got, w)
		}
	}
}

func TestProbeAllProbeCalledExactlyOncePerSource(t *testing.T) {
	sources := []render.Source{
		{ID: "x", KV: &render.KVSource{Bucket: "b", Key: "k"}},
		{ID: "y", KV: &render.KVSource{Bucket: "b", Key: "k"}},
	}
	var calls atomic.Int32
	probe := func(_ context.Context, _ render.Source) natsclient.Class {
		calls.Add(1)
		return natsclient.ClassOK
	}
	probeAll(context.Background(), sources, time.Second, probe)
	if got := calls.Load(); got != 2 {
		t.Errorf("probe called %d times, want 2", got)
	}
}

func TestProbeAllRespectsContextCancel(t *testing.T) {
	sources := []render.Source{
		{ID: "x", KV: &render.KVSource{Bucket: "b", Key: "k"}},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel before calling
	out := probeAll(ctx, sources, time.Second, func(_ context.Context, _ render.Source) natsclient.Class {
		time.Sleep(time.Second) // would block past ctx if budget didn't fire
		return natsclient.ClassOK
	})
	if len(out) != 0 {
		t.Errorf("expected empty result on canceled ctx, got %+v", out)
	}
}

func TestProbeAllEmptySources(t *testing.T) {
	out := probeAll(context.Background(), nil, time.Second, nil)
	if len(out) != 0 {
		t.Errorf("nil sources should yield empty map, got %+v", out)
	}
}

func TestProbeAllCancelsProbeCtxWhenBudgetExpires(t *testing.T) {
	// The probe receives a ctx derived from the budget. When the
	// budget fires, that ctx must be cancelled so the underlying
	// (now ctx-aware) NATS calls return immediately instead of
	// running to their own internal timeout.
	const budget = 100 * time.Millisecond
	sources := []render.Source{
		{ID: "x", KV: &render.KVSource{Bucket: "b", Key: "k"}},
	}
	probeReturned := make(chan struct{})
	probe := func(ctx context.Context, _ render.Source) natsclient.Class {
		defer close(probeReturned)
		select {
		case <-ctx.Done():
			return natsclient.ClassTransient
		case <-time.After(time.Second):
			t.Error("probe ctx never cancelled; budget did not propagate")
			return natsclient.ClassOK
		}
	}
	probeAll(context.Background(), sources, budget, probe)
	select {
	case <-probeReturned:
		// good: probe observed ctx cancellation and returned
	case <-time.After(500 * time.Millisecond):
		t.Errorf("probe goroutine did not exit within 500ms of probeAll returning")
	}
}
