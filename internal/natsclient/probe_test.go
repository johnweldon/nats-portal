package natsclient

import (
	"context"
	"sync/atomic"
	"testing"
)

type fakeProber struct {
	kvCalls, osCalls, reqCalls atomic.Int32
	kvResp, osResp, reqResp    Class
}

func (f *fakeProber) KVProbe(_ context.Context, _, _ string) Class {
	f.kvCalls.Add(1)
	return f.kvResp
}

func (f *fakeProber) OSProbe(_ context.Context, _, _ string) Class {
	f.osCalls.Add(1)
	return f.osResp
}

func (f *fakeProber) ReqProbe(_ context.Context, _ string) Class {
	f.reqCalls.Add(1)
	return f.reqResp
}

func TestProbeCacheCachesStableClasses(t *testing.T) {
	// Only ok and denied are stable for the launch.
	cases := []struct {
		name string
		cls  Class
	}{
		{"ok", ClassOK},
		{"denied", ClassDenied},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := NewProbeCache()
			f := &fakeProber{kvResp: tc.cls}
			ctx := context.Background()
			for range 5 {
				_ = c.ProbeKV(ctx, f, "b", "k")
			}
			if got := f.kvCalls.Load(); got != 1 {
				t.Errorf("KVProbe called %d times, want 1 (cached)", got)
			}
		})
	}
}

func TestProbeCacheReprobesMutableClasses(t *testing.T) {
	// missing and transient are NOT cached: the underlying state can
	// change during the launch (a KV key gets seeded, a connection
	// reconnects).
	cases := []struct {
		name string
		cls  Class
	}{
		{"missing", ClassMissing},
		{"transient", ClassTransient},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := NewProbeCache()
			f := &fakeProber{kvResp: tc.cls}
			ctx := context.Background()
			for range 3 {
				_ = c.ProbeKV(ctx, f, "b", "k")
			}
			if got := f.kvCalls.Load(); got != 3 {
				t.Errorf("%s should re-probe; calls = %d, want 3", tc.name, got)
			}
		})
	}
}

func TestProbeCacheTransitionsMissingToOK(t *testing.T) {
	// The realistic user scenario: page first rendered before the user
	// seeded the KV key (probe = missing), then user seeds and reloads
	// (probe should now return ok, not the cached missing).
	c := NewProbeCache()
	f := &fakeProber{kvResp: ClassMissing}
	ctx := context.Background()

	if got := c.ProbeKV(ctx, f, "b", "k"); got != ClassMissing {
		t.Fatalf("first probe = %q, want missing", got)
	}
	// User seeds the key; the prober now reports ok.
	f.kvResp = ClassOK
	if got := c.ProbeKV(ctx, f, "b", "k"); got != ClassOK {
		t.Errorf("after seeding, probe = %q, want ok (missing must not be cached)", got)
	}
}

func TestProbeCacheKeysAreSourceSpecific(t *testing.T) {
	c := NewProbeCache()
	f := &fakeProber{kvResp: ClassOK, osResp: ClassDenied, reqResp: ClassMissing}
	ctx := context.Background()
	if got := c.ProbeKV(ctx, f, "a", "k"); got != ClassOK {
		t.Errorf("kv class = %q", got)
	}
	if got := c.ProbeOS(ctx, f, "a", "k"); got != ClassDenied {
		t.Errorf("os class = %q (cache should not bleed across kinds)", got)
	}
	if got := c.ProbeReq(ctx, f, "a.k"); got != ClassMissing {
		t.Errorf("req class = %q", got)
	}
}
