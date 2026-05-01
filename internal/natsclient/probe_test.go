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
	cases := []struct {
		name string
		cls  Class
	}{
		{"ok", ClassOK},
		{"denied", ClassDenied},
		{"missing", ClassMissing},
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

func TestProbeCacheDoesNotCacheTransient(t *testing.T) {
	c := NewProbeCache()
	f := &fakeProber{kvResp: ClassTransient}
	ctx := context.Background()
	for range 3 {
		_ = c.ProbeKV(ctx, f, "b", "k")
	}
	if got := f.kvCalls.Load(); got != 3 {
		t.Errorf("transient should re-probe; calls = %d, want 3", got)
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
