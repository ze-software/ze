package dns

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	mdns "github.com/miekg/dns"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: a lookup with a deadline ends by then, and a silent first server leaves
// time for the second one, although the timeout of one server is longer.
// PREVENTS: a plugin that waits for a name past its own limit, and a dead first DNS
// server that makes every such lookup fail.
func TestServersShareTheDeadline(t *testing.T) {
	silent, _, stopSilent := silentServer(t)
	defer stopSilent()
	var count atomic.Int32
	answering, stop := testDNSServer(t, countingHandler("192.0.2.10", &count))
	defer stop()
	const limit = 2 * time.Second

	r := NewResolver(ResolverConfig{Servers: []string{silent, answering}, Timeout: 30})
	defer r.Close()
	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	records, _, status, err := r.ResolveWithTTLWithin(ctx, "time.example.net", mdns.TypeA)
	require.NoError(t, err)
	assert.Equal(t, []string{"192.0.2.10"}, records)
	assert.Equal(t, StatusSuccess, status)

	r.SetServers([]string{silent})
	ctx, cancel = context.WithTimeout(t.Context(), limit)
	defer cancel()
	start := time.Now()
	_, _, _, err = r.ResolveWithTTLWithin(ctx, "gone.example.net", mdns.TypeA)
	require.Error(t, err)
	assert.Less(t, time.Since(start), 2*limit, "the lookup went on past its deadline")
}

// VALIDATES: two servers that need 700 ms each to answer still answer a lookup that
// has 2 seconds.
// PREVENTS: time kept for a second try making every attempt too short for a distant
// server, such as one behind a satellite link.
func TestADistantServerHasTimeToAnswer(t *testing.T) {
	var count atomic.Int32
	answer := countingHandler("192.0.2.10", &count)
	distant := mdns.HandlerFunc(func(w mdns.ResponseWriter, m *mdns.Msg) {
		time.Sleep(700 * time.Millisecond)
		answer(w, m)
	})
	first, stopFirst := testDNSServer(t, distant)
	defer stopFirst()
	second, stopSecond := testDNSServer(t, distant)
	defer stopSecond()

	r := NewResolver(ResolverConfig{Servers: []string{first, second}, Timeout: 30})
	defer r.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	records, _, _, err := r.ResolveWithTTLWithin(ctx, "time.example.net", mdns.TypeA)
	require.NoError(t, err)
	assert.Equal(t, []string{"192.0.2.10"}, records)
}
