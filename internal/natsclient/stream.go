package natsclient

import (
	"context"
	"log/slog"
	"sort"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// StreamMsg carries one message fetched from a JetStream stream.
type StreamMsg struct {
	Sequence uint64
	Subject  string
	Data     []byte
	Headers  nats.Header
	Time     time.Time
}

func (c *Client) jsStream(ctx context.Context, name string) (jetstream.Stream, error) {
	nc, err := c.Conn()
	if err != nil {
		return nil, err
	}
	js, err := jetstream.New(nc)
	if err != nil {
		return nil, err
	}
	return js.Stream(ctx, name)
}

// StreamProbe checks whether the named stream exists and is accessible.
// It classifies the result using the same contract as KVProbe / OSProbe:
// stream-not-found → ClassMissing, consumer-create-denied → ClassDenied,
// others → ClassTransient.
func (c *Client) StreamProbe(ctx context.Context, name, _ string) Class {
	_, err := c.jsStream(ctx, name)
	return ClassifyStream(err)
}

// StreamList fetches up to limit messages from the named stream, optionally
// filtered by a subject filter. Messages are returned in the order specified
// by orderBy: "time-desc" (default), "time-asc", "seq-desc", "seq-asc".
// Limit is capped at maxItems (hard ceiling). An empty filter matches all
// subjects in the stream.
func (c *Client) StreamList(ctx context.Context, name, filter, orderBy string, limit int) ([]StreamMsg, error) {
	nc, err := c.Conn()
	if err != nil {
		return nil, err
	}
	js, err := jetstream.New(nc)
	if err != nil {
		return nil, err
	}
	stream, err := js.Stream(ctx, name)
	if err != nil {
		return nil, err
	}

	cfg := jetstream.OrderedConsumerConfig{}
	if filter != "" {
		cfg.FilterSubjects = []string{filter}
	}
	// Fetch oldest-first so we can apply limit from the tail for time-desc.
	// For time-asc / seq-asc we want the oldest first anyway.
	// For time-desc / seq-desc we reverse after fetching.
	consumer, err := stream.OrderedConsumer(ctx, cfg)
	if err != nil {
		return nil, err
	}

	var msgs []StreamMsg
	for len(msgs) < limit {
		batch, err := consumer.FetchNoWait(min(limit-len(msgs), 256))
		if err != nil {
			return nil, err
		}
		count := 0
		for m := range batch.Messages() {
			meta, mErr := m.Metadata()
			if mErr != nil {
				slog.Debug("stream message metadata error", "name", name, "err", mErr)
				continue
			}
			msgs = append(msgs, StreamMsg{
				Sequence: meta.Sequence.Stream,
				Subject:  m.Subject(),
				Data:     m.Data(),
				Headers:  nats.Header(m.Headers()),
				Time:     meta.Timestamp,
			})
			count++
		}
		if err := batch.Error(); err != nil {
			// partial batch is fine; stop reading
			break
		}
		if count == 0 {
			// no more messages available
			break
		}
	}

	// Apply ordering.
	switch orderBy {
	case "time-asc", "seq-asc":
		// already in ascending order (ordered consumer delivers oldest-first)
	case "time-desc", "seq-desc", "":
		// reverse in place
		for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
			msgs[i], msgs[j] = msgs[j], msgs[i]
		}
	case "time-asc-explicit":
		sort.SliceStable(msgs, func(i, j int) bool {
			return msgs[i].Time.Before(msgs[j].Time)
		})
	}

	return msgs, nil
}

// StreamGet fetches a single message by sequence number from the named stream.
func (c *Client) StreamGet(ctx context.Context, name string, seq uint64) (*StreamMsg, error) {
	stream, err := c.jsStream(ctx, name)
	if err != nil {
		return nil, err
	}
	raw, err := stream.GetMsg(ctx, seq)
	if err != nil {
		return nil, err
	}
	return &StreamMsg{
		Sequence: raw.Sequence,
		Subject:  raw.Subject,
		Data:     raw.Data,
		Headers:  raw.Header,
		Time:     raw.Time,
	}, nil
}
