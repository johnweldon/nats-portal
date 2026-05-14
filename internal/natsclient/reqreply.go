package natsclient

import (
	"context"
	"time"
)

// RequestSubject sends payload on subject and returns the reply data.
// The effective timeout is the smaller of timeout and the parent ctx's
// remaining deadline.
func (c *Client) RequestSubject(ctx context.Context, subject string, payload []byte, timeout time.Duration) ([]byte, error) {
	nc, err := c.Conn()
	if err != nil {
		return nil, err
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	// Wrap with a timeout, but only if it tightens the parent deadline.
	rctx := ctx
	if dl, ok := ctx.Deadline(); !ok || time.Until(dl) > timeout {
		var cancel context.CancelFunc
		rctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	msg, err := nc.RequestWithContext(rctx, subject, payload)
	if err != nil {
		return nil, err
	}
	return msg.Data, nil
}

// ReqProbe verifies publish permission on subject. It publishes an
// empty message to subject and reads any -ERR the server sends back
// after a short flush; absence of error within the flush window is
// treated as ClassOK.
//
// Caveats the caller should know about:
//
//  1. A real responder listening on subject WILL receive the empty
//     payload. Responders are expected to ignore unknown / empty
//     payloads; if yours doesn't, set the source's class some other way
//     and skip the probe.
//  2. nats-server delivers permission denials asynchronously. If the
//     -ERR doesn't arrive within FlushTimeout(1s), we conservatively
//     report ok; the real request will surface ClassDenied later.
//  3. A synthetic "probe-only" subject would avoid (1) but break strict
//     allow-list perms that name the exact subject — so we publish to
//     the real one.
func (c *Client) ReqProbe(ctx context.Context, subject string) Class {
	nc, err := c.Conn()
	if err != nil {
		return Classify(err)
	}
	if err := nc.Publish(subject, nil); err != nil {
		return Classify(err)
	}
	// Bound the flush by whatever's smaller: 1s, or the parent ctx's
	// remaining deadline. FlushTimeout has no ctx-aware variant; this
	// is the best we can do without leaking goroutines past ctx cancel.
	flushTimeout := time.Second
	if dl, ok := ctx.Deadline(); ok {
		if remain := time.Until(dl); remain < flushTimeout {
			flushTimeout = remain
		}
	}
	if flushTimeout <= 0 {
		return ClassTransient
	}
	if err := nc.FlushTimeout(flushTimeout); err != nil {
		return Classify(err)
	}
	if lerr := nc.LastError(); lerr != nil {
		return Classify(lerr)
	}
	return ClassOK
}
