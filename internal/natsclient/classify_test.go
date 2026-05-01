package natsclient

import (
	"errors"
	"testing"

	"github.com/nats-io/nats.go"
)

func TestClassifyNilIsOK(t *testing.T) {
	if got := Classify(nil); got != ClassOK {
		t.Errorf("Classify(nil) = %q, want %q", got, ClassOK)
	}
}

func TestClassifyTypedErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want Class
	}{
		{"auth", nats.ErrAuthorization, ClassDenied},
		{"auth expired", nats.ErrAuthExpired, ClassDenied},
		{"auth revoked", nats.ErrAuthRevoked, ClassDenied},
		{"kv not found", nats.ErrKeyNotFound, ClassMissing},
		{"bucket not found", nats.ErrBucketNotFound, ClassMissing},
		{"no responders", nats.ErrNoResponders, ClassMissing},
		{"stream not found", nats.ErrStreamNotFound, ClassMissing},
		{"timeout", nats.ErrTimeout, ClassTransient},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Classify(tt.err); got != tt.want {
				t.Errorf("Classify(%v) = %q, want %q", tt.err, got, tt.want)
			}
		})
	}
}

func TestClassifyStringErrors(t *testing.T) {
	tests := []struct {
		msg  string
		want Class
	}{
		{"Permission Denied for subject foo", ClassDenied},
		{"the user is not authorized to do that", ClassDenied},
		{"object not found", ClassMissing},
		{"stream not found", ClassMissing},
		{"bucket not found", ClassMissing},
		{"key not found", ClassMissing},
		{"no message found in stream", ClassMissing},
	}
	for _, tt := range tests {
		t.Run(tt.msg, func(t *testing.T) {
			if got := Classify(errors.New(tt.msg)); got != tt.want {
				t.Errorf("Classify(%q) = %q, want %q", tt.msg, got, tt.want)
			}
		})
	}
}

func TestClassifyUnknownIsTransient(t *testing.T) {
	cases := []error{
		errors.New("connection reset by peer"),
		errors.New("disconnected"),
		errors.New("EOF"),
		errors.New("dial tcp: i/o timeout"),
		errors.New("brand-new error never seen before"),
	}
	for _, e := range cases {
		if got := Classify(e); got != ClassTransient {
			t.Errorf("Classify(%v) = %q, want %q (unknown -> transient is the safe default)",
				e, got, ClassTransient)
		}
	}
}
