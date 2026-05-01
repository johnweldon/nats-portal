//go:build integration

// Package natstest spins up an in-process nats-server for integration
// tests. The build tag keeps nats-server/v2 out of production binaries:
// `go build` and the default `make build` never link it.
package natstest

import (
	"testing"
	"time"

	"github.com/nats-io/nats-server/v2/server"
)

// Start runs an ephemeral nats-server on 127.0.0.1 with JetStream
// enabled. Returns the client URL and a stop func the caller must
// call (typically `t.Cleanup(stop)`).
//
// Each call gets its own t.TempDir() store so JetStream state doesn't
// leak between tests.
func Start(t *testing.T) (url string, stop func()) {
	t.Helper()
	opts := &server.Options{
		Host:      "127.0.0.1",
		Port:      -1, // OS picks
		JetStream: true,
		StoreDir:  t.TempDir(),
		NoLog:     true,
		NoSigs:    true,
	}
	s, err := server.NewServer(opts)
	if err != nil {
		t.Fatalf("natstest: NewServer: %v", err)
	}
	go s.Start()
	if !s.ReadyForConnections(5 * time.Second) {
		s.Shutdown()
		t.Fatal("natstest: server did not become ready")
	}
	return s.ClientURL(), func() {
		s.Shutdown()
		s.WaitForShutdown()
	}
}
