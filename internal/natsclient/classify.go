// Package natsclient owns the NATS connection lifetime, the source-error
// classifier, and the source-kind adapters (KV, Object Store, req/reply).
//
// The classifier maps any error returned from the underlying nats.go calls
// into one of four classes that the renderer and SSE layers consume. The
// rule of thumb: when in doubt, classify as Transient. False-Transient
// (showing "reconnecting" for a permanent state) is fixed by the next
// page reload; false-Denied or false-Missing hides content the user could
// otherwise have seen.
package natsclient

import (
	"errors"
	"strings"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// Class is the four-valued source state. Renderer/SSE branch on this.
type Class string

const (
	ClassOK        Class = "ok"
	ClassDenied    Class = "denied"
	ClassMissing   Class = "missing"
	ClassTransient Class = "transient"
)

// Classify maps a NATS-flavored error into a Class. The nil error maps
// to ClassOK so callers can write `Classify(err)` once at probe time.
func Classify(err error) Class {
	if err == nil {
		return ClassOK
	}
	switch {
	case errors.Is(err, nats.ErrAuthorization),
		errors.Is(err, nats.ErrAuthExpired),
		errors.Is(err, nats.ErrAuthRevoked):
		return ClassDenied
	case errors.Is(err, nats.ErrKeyNotFound),
		errors.Is(err, nats.ErrBucketNotFound),
		errors.Is(err, nats.ErrNoResponders),
		errors.Is(err, nats.ErrNoMatchingStream),
		errors.Is(err, nats.ErrStreamNotFound),
		errors.Is(err, jetstream.ErrKeyNotFound),
		errors.Is(err, jetstream.ErrBucketNotFound),
		errors.Is(err, jetstream.ErrNoKeysFound),
		errors.Is(err, jetstream.ErrObjectNotFound),
		errors.Is(err, jetstream.ErrNoObjectsFound),
		errors.Is(err, jetstream.ErrStreamNotFound),
		errors.Is(err, jetstream.ErrMsgNotFound):
		return ClassMissing
	case errors.Is(err, nats.ErrTimeout):
		return ClassTransient
	}
	// Fall back to substring matching for errors that come back from the
	// server as wrapped strings rather than typed sentinels. Object Store
	// and JetStream API errors often arrive this way.
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "permission denied"),
		strings.Contains(msg, "not authorized"),
		strings.Contains(msg, "unauthorized"),
		strings.Contains(msg, "consumer create"),
		strings.Contains(msg, "no responders on jetstream api"):
		return ClassDenied
	case strings.Contains(msg, "object not found"),
		strings.Contains(msg, "no message found"),
		strings.Contains(msg, "stream not found"),
		strings.Contains(msg, "bucket not found"),
		strings.Contains(msg, "key not found"),
		strings.Contains(msg, "message not found"):
		return ClassMissing
	}
	return ClassTransient
}

// ClassifyStream maps stream-adapter errors to a Class. Stream errors
// include the same auth/not-found sentinels as Classify, plus:
//   - stream-not-found → ClassMissing
//   - consumer-create-denied / no-responders-on-jetstream-api → ClassDenied
//   - unrecognized → ClassTransient (safe default per package convention)
func ClassifyStream(err error) Class {
	return Classify(err)
}
