package cmd

import (
	"net"
	"testing"
)

func TestLoopbackListenerBindsAndCloses(t *testing.T) {
	ln, err := loopbackListener(0)
	if err != nil {
		t.Fatalf("loopbackListener: %v", err)
	}
	defer ln.Close()
	tcp, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("addr type = %T, want *net.TCPAddr", ln.Addr())
	}
	if !tcp.IP.IsLoopback() {
		t.Fatalf("bound to %v, want loopback", tcp.IP)
	}
}
