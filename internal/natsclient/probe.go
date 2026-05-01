package natsclient

import (
	"context"
	"sync"
)

// Prober is the minimum surface a probe-cache needs from a NATS client.
// *Client satisfies it; tests can substitute a fake without spinning up
// a server.
type Prober interface {
	KVProbe(ctx context.Context, bucket, key string) Class
	OSProbe(ctx context.Context, bucket, object string) Class
	ReqProbe(ctx context.Context, subject string) Class
}

// ProbeCache caches probe results for the lifetime of a launch.
//
// We cache only ok / denied / missing because those are stable for the
// duration of a single -creds invocation: a NATS user JWT cannot suddenly
// gain permissions or have a key spring into existence (it can disappear
// — but a now-missing key was missing the moment we probed; the cache
// staying "ok" until the next launch is the conservative answer).
//
// ClassTransient is never cached: the connection might be reconnecting,
// in which case the next render should re-probe.
type ProbeCache struct {
	mu      sync.Mutex
	results map[string]Class
}

// NewProbeCache returns an empty cache.
func NewProbeCache() *ProbeCache {
	return &ProbeCache{results: map[string]Class{}}
}

// Lookup returns the cached class and ok=true if present.
func (c *ProbeCache) Lookup(key string) (Class, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cls, ok := c.results[key]
	return cls, ok
}

// store records a result if it's worth caching.
func (c *ProbeCache) store(key string, cls Class) {
	if cls == ClassTransient {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.results[key] = cls
}

// ProbeKV probes a KV (bucket, key) via p, caching the result.
func (c *ProbeCache) ProbeKV(ctx context.Context, p Prober, bucket, key string) Class {
	k := "kv|" + bucket + "|" + key
	if cls, ok := c.Lookup(k); ok {
		return cls
	}
	cls := p.KVProbe(ctx, bucket, key)
	c.store(k, cls)
	return cls
}

// ProbeOS probes an OS (bucket, object) via p, caching the result.
func (c *ProbeCache) ProbeOS(ctx context.Context, p Prober, bucket, object string) Class {
	k := "os|" + bucket + "|" + object
	if cls, ok := c.Lookup(k); ok {
		return cls
	}
	cls := p.OSProbe(ctx, bucket, object)
	c.store(k, cls)
	return cls
}

// ProbeReq probes a req/reply subject via p, caching the result.
func (c *ProbeCache) ProbeReq(ctx context.Context, p Prober, subject string) Class {
	k := "req|" + subject
	if cls, ok := c.Lookup(k); ok {
		return cls
	}
	cls := p.ReqProbe(ctx, subject)
	c.store(k, cls)
	return cls
}
