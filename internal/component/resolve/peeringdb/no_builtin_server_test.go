// Design: docs/architecture/resolve.md
package peeringdb

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// VALIDATES: AC-2(c) -- NewPeeringDB refuses empty, whitespace, or non-HTTP(S)
// URLs instead of falling back to a built-in PeeringDB URL.
// PREVENTS: a caller passing an empty config leaf silently contacting
// www.peeringdb.com.
func TestEmptyServerIsRefused(t *testing.T) {
	for _, input := range []string{"", "   ", "\t\n"} {
		c, err := NewPeeringDB(input)
		if err == nil {
			t.Errorf("NewPeeringDB(%q) = %+v, want error", input, c)
			continue
		}
		if !errors.Is(err, ErrEmptyURL) {
			t.Errorf("NewPeeringDB(%q) error = %v, want ErrEmptyURL", input, err)
		}
		if !strings.Contains(err.Error(), "set system peeringdb url "+KnownURL) {
			t.Errorf("NewPeeringDB(%q) error = %q, want fix line naming %s", input, err.Error(), KnownURL)
		}
	}

	for _, bad := range []string{"ftp://peeringdb.example", "not-a-url", "https://"} {
		if c, err := NewPeeringDB(bad); err == nil {
			t.Errorf("NewPeeringDB(%q) = %+v, want error", bad, c)
		}
	}
}

// VALIDATES: AC-5 & AC-27 -- a PeeringDB client whose source-address has not
// been set refuses the query without contacting the server, and a non-local
// source-address fails the dial bind rather than being ignored.
// PREVENTS: outbound PeeringDB queries bypassing system peeringdb source-address.
func TestPeeringDBSourceAddress(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fakeHandler(w, r)
	}))
	defer srv.Close()

	c, err := NewPeeringDB(srv.URL)
	if err != nil {
		t.Fatalf("NewPeeringDB: %v", err)
	}

	if _, err := c.LookupASN(context.Background(), 65001); err == nil {
		t.Fatal("LookupASN without source-address succeeded, want error")
	}
	if got := hits.Load(); got != 0 {
		t.Fatalf("server received %d request(s) with empty source-address, want 0", got)
	}

	// Non-local RFC 5737 address must fail the bind without reaching the server.
	c.SetSourceAddress("192.0.2.9")
	if _, err := c.LookupASN(context.Background(), 65001); err == nil {
		t.Fatal("LookupASN with non-local source-address succeeded, want bind error")
	}
	if got := hits.Load(); got != 0 {
		t.Fatalf("server received %d request(s) with non-local source-address, want 0", got)
	}

	// Explicit loopback source reaches the local test server.
	c.SetSourceAddress("127.0.0.1")
	counts, err := c.LookupASN(context.Background(), 65001)
	if err != nil {
		t.Fatalf("LookupASN with 127.0.0.1 source-address: %v", err)
	}
	if counts.IPv4 != 65001 || hits.Load() != 1 {
		t.Fatalf("counts=%+v hits=%d, want IPv4=65001 hits=1", counts, hits.Load())
	}
}
