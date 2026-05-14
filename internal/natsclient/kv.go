package natsclient

import (
	"context"
	"errors"

	"github.com/nats-io/nats.go/jetstream"
)

// KVValue carries one revision read from a KV bucket.
type KVValue struct {
	Bucket string
	Key    string
	Data   []byte
	Rev    uint64
}

func (c *Client) kvBucket(ctx context.Context, bucket string) (jetstream.KeyValue, error) {
	nc, err := c.Conn()
	if err != nil {
		return nil, err
	}
	js, err := jetstream.New(nc)
	if err != nil {
		return nil, err
	}
	return js.KeyValue(ctx, bucket)
}

// KVProbe attempts a Get(key) and returns the resulting Class.
// Probe semantics: cheapest call that distinguishes ok / denied / missing
// without invoking responders or holding open watches.
func (c *Client) KVProbe(ctx context.Context, bucket, key string) Class {
	kv, err := c.kvBucket(ctx, bucket)
	if err != nil {
		return Classify(err)
	}
	_, err = kv.Get(ctx, key)
	return Classify(err)
}

// KVGet returns the current value and its revision.
func (c *Client) KVGet(ctx context.Context, bucket, key string) (*KVValue, error) {
	kv, err := c.kvBucket(ctx, bucket)
	if err != nil {
		return nil, err
	}
	entry, err := kv.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	return &KVValue{
		Bucket: bucket,
		Key:    key,
		Data:   entry.Value(),
		Rev:    entry.Revision(),
	}, nil
}

// KVWatch starts a watch on (bucket, key) and forwards updates on the
// returned channel. The channel closes when ctx is canceled or the
// underlying watcher errors out.
func (c *Client) KVWatch(ctx context.Context, bucket, key string) (<-chan KVValue, error) {
	kv, err := c.kvBucket(ctx, bucket)
	if err != nil {
		return nil, err
	}
	watcher, err := kv.Watch(ctx, key, jetstream.IgnoreDeletes())
	if err != nil {
		return nil, err
	}
	out := make(chan KVValue, 4)
	go func() {
		defer watcher.Stop()
		defer close(out)
		for {
			select {
			case <-ctx.Done():
				return
			case entry, ok := <-watcher.Updates():
				if !ok {
					return
				}
				if entry == nil {
					// EndOfInitialValues marker; keep listening
					continue
				}
				v := KVValue{
					Bucket: entry.Bucket(),
					Key:    entry.Key(),
					Data:   entry.Value(),
					Rev:    entry.Revision(),
				}
				select {
				case out <- v:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out, nil
}

// KVListKeys returns up to max keys from the bucket, filtered by the
// user's NATS perms. Empty bucket returns nil, nil (not an error).
func (c *Client) KVListKeys(ctx context.Context, bucket string, max int) ([]string, error) {
	kv, err := c.kvBucket(ctx, bucket)
	if err != nil {
		return nil, err
	}
	keys, err := kv.Keys(ctx)
	if errors.Is(err, jetstream.ErrNoKeysFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if max > 0 && len(keys) > max {
		keys = keys[:max]
	}
	return keys, nil
}
