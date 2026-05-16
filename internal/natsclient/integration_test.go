//go:build integration

package natsclient_test

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/johnweldon/nats-portal/internal/natsclient"
	"github.com/johnweldon/nats-portal/internal/natstest"
)

func newClientForServer(t *testing.T) (*natsclient.Client, *nats.Conn, func()) {
	t.Helper()
	url, stop := natstest.Start(t)
	cli := natsclient.New(natsclient.Auth{URL: url})
	// also open a fixture conn so tests can pre-seed buckets/responders
	fix, err := nats.Connect(url)
	if err != nil {
		stop()
		t.Fatalf("fixture conn: %v", err)
	}
	cleanup := func() {
		fix.Close()
		cli.Close()
		stop()
	}
	return cli, fix, cleanup
}

func TestKVProbeAndWatch(t *testing.T) {
	cli, fix, cleanup := newClientForServer(t)
	defer cleanup()

	js, err := fix.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	kv, err := js.CreateKeyValue(&nats.KeyValueConfig{Bucket: "docs"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kv.PutString("notes", "hello"); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if got := cli.KVProbe(ctx, "docs", "notes"); got != natsclient.ClassOK {
		t.Errorf("probe present = %q, want ok", got)
	}
	if got := cli.KVProbe(ctx, "docs", "missing-key"); got != natsclient.ClassMissing {
		t.Errorf("probe missing key = %q, want missing", got)
	}
	if got := cli.KVProbe(ctx, "no-such-bucket", "x"); got != natsclient.ClassMissing {
		t.Errorf("probe missing bucket = %q, want missing", got)
	}

	// initial read via Watch
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	updates, err := cli.KVWatch(wctx, "docs", "notes")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case v := <-updates:
		if string(v.Data) != "hello" {
			t.Errorf("first watch value = %q, want hello", v.Data)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("watch initial read timeout")
	}

	// push an update
	if _, err := kv.PutString("notes", "world"); err != nil {
		t.Fatal(err)
	}
	select {
	case v := <-updates:
		if string(v.Data) != "world" {
			t.Errorf("second watch value = %q, want world", v.Data)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("watch update timeout")
	}
}

func TestObjectStoreInfoGetList(t *testing.T) {
	cli, fix, cleanup := newClientForServer(t)
	defer cleanup()

	js, err := fix.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	store, err := js.CreateObjectStore(&nats.ObjectStoreConfig{Bucket: "docs"})
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("hello world")
	if _, err := store.PutBytes("greeting.txt", payload); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	if got := cli.OSProbe(ctx, "docs", "greeting.txt"); got != natsclient.ClassOK {
		t.Errorf("probe present = %q, want ok", got)
	}
	if got := cli.OSProbe(ctx, "docs", "missing.txt"); got != natsclient.ClassMissing {
		t.Errorf("probe missing = %q, want missing", got)
	}

	info, err := cli.OSInfo(ctx, "docs", "greeting.txt")
	if err != nil {
		t.Fatalf("OSInfo: %v", err)
	}
	if info.Size != uint64(len(payload)) {
		t.Errorf("info size = %d, want %d", info.Size, len(payload))
	}

	var buf bytes.Buffer
	if err := cli.OSGet(ctx, "docs", "greeting.txt", &buf); err != nil {
		t.Fatalf("OSGet: %v", err)
	}
	if !bytes.Equal(buf.Bytes(), payload) {
		t.Errorf("OSGet bytes = %q, want %q", buf.Bytes(), payload)
	}

	infos, err := cli.OSList(ctx, "docs", 10)
	if err != nil {
		t.Fatalf("OSList: %v", err)
	}
	if len(infos) != 1 || infos[0].Name != "greeting.txt" {
		t.Errorf("OSList = %+v", infos)
	}
}

func TestRequestSubject(t *testing.T) {
	cli, fix, cleanup := newClientForServer(t)
	defer cleanup()

	// echo responder
	sub, err := fix.Subscribe("svc.echo", func(m *nats.Msg) {
		_ = m.Respond(append([]byte("re:"), m.Data...))
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Unsubscribe()

	ctx := context.Background()
	reply, err := cli.RequestSubject(ctx, "svc.echo", []byte("hi"), 2*time.Second)
	if err != nil {
		t.Fatalf("RequestSubject: %v", err)
	}
	if string(reply) != "re:hi" {
		t.Errorf("reply = %q, want re:hi", reply)
	}
}

func TestRequestNoResponders(t *testing.T) {
	cli, _, cleanup := newClientForServer(t)
	defer cleanup()

	ctx := context.Background()
	_, err := cli.RequestSubject(ctx, "no.one.listening", nil, 200*time.Millisecond)
	if err == nil {
		t.Fatal("expected error for no responders")
	}
	if got := natsclient.Classify(err); got != natsclient.ClassMissing {
		t.Errorf("Classify(no-responders) = %q, want missing", got)
	}
}

func TestProbeCacheIntegration(t *testing.T) {
	cli, fix, cleanup := newClientForServer(t)
	defer cleanup()

	js, err := fix.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	kv, err := js.CreateKeyValue(&nats.KeyValueConfig{Bucket: "docs"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kv.PutString("k", "v"); err != nil {
		t.Fatal(err)
	}

	cache := natsclient.NewProbeCache()
	ctx := context.Background()

	if got := cache.ProbeKV(ctx, cli, "docs", "k"); got != natsclient.ClassOK {
		t.Errorf("first = %q", got)
	}
	// second call uses same Prober; cache should serve the answer
	// directly. We can't count NATS hits here -- consistent value is
	// what we assert. (Hit-count behavior is covered by the unit-level
	// fakeProber test.)
	if got := cache.ProbeKV(ctx, cli, "docs", "k"); got != natsclient.ClassOK {
		t.Errorf("cached = %q", got)
	}
}

// TestObjInfoMetadata verifies that ObjInfo.Metadata is populated from
// jetstream.ObjectMeta.Metadata and that OSInfo/OSList both surface it.
func TestObjInfoMetadata(t *testing.T) {
	cli, fix, cleanup := newClientForServer(t)
	defer cleanup()

	ctx := context.Background()
	js, err := jetstream.New(fix)
	if err != nil {
		t.Fatal(err)
	}
	store, err := js.CreateObjectStore(ctx, jetstream.ObjectStoreConfig{Bucket: "artifacts"})
	if err != nil {
		t.Fatal(err)
	}

	// Put an object with Metadata["Nats-Author"] set.
	_, err = store.Put(ctx, jetstream.ObjectMeta{
		Name:     "manual.pdf",
		Metadata: map[string]string{"Nats-Author": "alice"},
	}, strings.NewReader("pdf content"))
	if err != nil {
		t.Fatalf("store.Put: %v", err)
	}

	// OSInfo should carry the metadata.
	info, err := cli.OSInfo(ctx, "artifacts", "manual.pdf")
	if err != nil {
		t.Fatalf("OSInfo: %v", err)
	}
	if got := info.Metadata["Nats-Author"]; got != "alice" {
		t.Errorf("OSInfo Metadata[Nats-Author] = %q, want alice", got)
	}

	// OSList should carry the same metadata on each entry.
	infos, err := cli.OSList(ctx, "artifacts", 10)
	if err != nil {
		t.Fatalf("OSList: %v", err)
	}
	if len(infos) != 1 {
		t.Fatalf("OSList len = %d, want 1", len(infos))
	}
	if got := infos[0].Metadata["Nats-Author"]; got != "alice" {
		t.Errorf("OSList[0] Metadata[Nats-Author] = %q, want alice", got)
	}

	// An object without metadata should not panic; Metadata is nil-safe.
	_, err = store.Put(ctx, jetstream.ObjectMeta{Name: "readme.txt"}, strings.NewReader("text"))
	if err != nil {
		t.Fatalf("store.Put (no meta): %v", err)
	}
	noMeta, err := cli.OSInfo(ctx, "artifacts", "readme.txt")
	if err != nil {
		t.Fatalf("OSInfo (no meta): %v", err)
	}
	if noMeta.Metadata["Nats-Author"] != "" {
		t.Errorf("expected empty Nats-Author for object with no metadata")
	}
}
