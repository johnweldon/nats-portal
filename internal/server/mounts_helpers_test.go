package server

import (
	"testing"

	"github.com/johnweldon/nats-portal/internal/mounts"
)

func TestParseStreamSeq(t *testing.T) {
	cases := []struct {
		in    string
		want  uint64
		valid bool
	}{
		{"seq-0", 0, true},
		{"seq-1", 1, true},
		{"seq-12345", 12345, true},
		{"seq-", 0, false},
		{"seq-abc", 0, false},
		{"abc-1", 0, false},
		{"", 0, false},
		{"seq-1-extra", 0, false},
		{"../seq-1", 0, false},
	}
	for _, c := range cases {
		got, ok := parseStreamSeq(c.in)
		if ok != c.valid || got != c.want {
			t.Errorf("parseStreamSeq(%q) = (%d, %v); want (%d, %v)",
				c.in, got, ok, c.want, c.valid)
		}
	}
}

func TestStreamListLimit(t *testing.T) {
	cases := []struct {
		name     string
		stream   *mounts.StreamMount
		maxItems int
		want     int
	}{
		{"default", &mounts.StreamMount{}, 0, 50},
		{"configured under max", &mounts.StreamMount{Limit: 25}, 100, 25},
		{"clamped to max", &mounts.StreamMount{Limit: 500}, 100, 100},
		{"default clamped to max", &mounts.StreamMount{}, 10, 10},
	}
	for _, c := range cases {
		if got := streamListLimit(c.stream, c.maxItems); got != c.want {
			t.Errorf("%s: streamListLimit = %d; want %d", c.name, got, c.want)
		}
	}
}
