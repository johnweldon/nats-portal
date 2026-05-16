package natsclient

import (
	"context"
	"io"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

// ObjInfo summarizes a single Object Store object.
type ObjInfo struct {
	Bucket      string
	Name        string
	Size        uint64
	Digest      string
	Description string
	ContentType string            // from object metadata Headers["Content-Type"]
	Metadata    map[string]string // from jetstream.ObjectMeta.Metadata (typed, not raw headers)
	UpdatedAt   time.Time
}

func (c *Client) osBucket(ctx context.Context, bucket string) (jetstream.ObjectStore, error) {
	nc, err := c.Conn()
	if err != nil {
		return nil, err
	}
	js, err := jetstream.New(nc)
	if err != nil {
		return nil, err
	}
	return js.ObjectStore(ctx, bucket)
}

// OSProbe attempts a GetInfo(name) and returns the resulting Class.
func (c *Client) OSProbe(ctx context.Context, bucket, name string) Class {
	store, err := c.osBucket(ctx, bucket)
	if err != nil {
		return Classify(err)
	}
	_, err = store.GetInfo(ctx, name)
	return Classify(err)
}

// OSInfo returns metadata for one object.
func (c *Client) OSInfo(ctx context.Context, bucket, name string) (*ObjInfo, error) {
	store, err := c.osBucket(ctx, bucket)
	if err != nil {
		return nil, err
	}
	info, err := store.GetInfo(ctx, name)
	if err != nil {
		return nil, err
	}
	return toObjInfo(bucket, info), nil
}

// OSGet streams the object body to w. Caller is responsible for setting
// HTTP response headers from a prior OSInfo call if desired.
func (c *Client) OSGet(ctx context.Context, bucket, name string, w io.Writer) error {
	store, err := c.osBucket(ctx, bucket)
	if err != nil {
		return err
	}
	r, err := store.Get(ctx, name)
	if err != nil {
		return err
	}
	defer r.Close()
	_, err = io.Copy(w, r)
	return err
}

// OSList returns up to max objects in the bucket, filtered by the user's
// NATS perms. Empty bucket returns nil, nil (not an error).
func (c *Client) OSList(ctx context.Context, bucket string, max int) ([]ObjInfo, error) {
	store, err := c.osBucket(ctx, bucket)
	if err != nil {
		return nil, err
	}
	infos, err := store.List(ctx)
	if err != nil {
		if Classify(err) == ClassMissing {
			return nil, nil
		}
		return nil, err
	}
	out := make([]ObjInfo, 0, len(infos))
	for _, i := range infos {
		out = append(out, *toObjInfo(bucket, i))
		if max > 0 && len(out) >= max {
			break
		}
	}
	return out, nil
}

func toObjInfo(bucket string, i *jetstream.ObjectInfo) *ObjInfo {
	o := &ObjInfo{
		Bucket:      bucket,
		Name:        i.Name,
		Size:        i.Size,
		Digest:      i.Digest,
		Description: i.Description,
		Metadata:    i.Metadata,
		UpdatedAt:   i.ModTime,
	}
	if vs, ok := i.Headers["Content-Type"]; ok && len(vs) > 0 {
		o.ContentType = vs[0]
	}
	return o
}
