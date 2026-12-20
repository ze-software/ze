package config

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func registerTestContributor(t *testing.T, name string, fn ListenerContributor) {
	t.Helper()
	RegisterListenerContributor(name, fn)
	t.Cleanup(func() {
		listenerContributorsMu.Lock()
		delete(listenerContributors, name)
		listenerContributorsMu.Unlock()
	})
}

// TestListenerContributorJoinsConflictCheck verifies that endpoints returned by
// a registered ListenerContributor are collected by CollectListeners and checked
// against ze:listener services by ValidateListenerConflicts.
// VALIDATES: RegisterListenerContributor feeds CollectListeners and conflict detection.
// PREVENTS: Contributed endpoints being bypassed during config validation.
func TestListenerContributorJoinsConflictCheck(t *testing.T) {
	schema := listenerTestSchema(t)
	tree := NewTree()

	env := NewTree()
	ssh := NewTree()
	ssh.Set("enabled", "true")
	srv := NewTree()
	srv.Set("ip", "0.0.0.0")
	srv.Set("port", "2222")
	ssh.AddListEntry("server", "main", srv)
	env.SetContainer("ssh", ssh)
	tree.SetContainer("environment", env)

	registerTestContributor(t, "test-contributor-conflict", func(*Tree, *Schema) []ListenerEndpoint {
		return []ListenerEndpoint{
			{
				Service:  "custom-ingress",
				Protocol: ProtocolTCP,
				IP:       net.ParseIP("192.0.2.1"),
				Port:     2222,
			},
		}
	})

	endpoints := CollectListeners(tree, schema)
	err := ValidateListenerConflicts(endpoints)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ssh main")
	assert.Contains(t, err.Error(), "custom-ingress")
	assert.Contains(t, err.Error(), "2222")
}

// TestCollectListenersWithDefaultsContributesOnce verifies that the endpoint a
// registered ListenerContributor returns reaches CollectListenersWithDefaults,
// the collector ze doctor probes from, exactly once.
// VALIDATES: CollectListenersWithDefaults takes contributed endpoints from
// CollectListeners alone.
// PREVENTS: Each contributed endpoint (a container's published port) being
// probed and reported twice by ze doctor.
func TestCollectListenersWithDefaultsContributesOnce(t *testing.T) {
	schema := listenerTestSchema(t)
	registerTestContributor(t, "test-contributor-once", func(*Tree, *Schema) []ListenerEndpoint {
		return []ListenerEndpoint{
			{
				Service:  "custom-ingress-once",
				Protocol: ProtocolTCP,
				IP:       net.ParseIP("192.0.2.1"),
				Port:     8081,
			},
		}
	})

	contributed := 0
	for _, ep := range CollectListenersWithDefaults(NewTree(), schema) {
		if ep.Service == "custom-ingress-once" {
			contributed++
		}
	}
	assert.Equal(t, 1, contributed, "the contributed endpoint must be collected once")
}

// TestPortRangeOverlapIsAConflict verifies inclusive port-range conflict
// detection, single-port-inside-range detection, range formatting in error
// text, and adjacent non-overlapping ranges passing.
// VALIDATES: ListenerEndpoint.EndPort range overlap semantics in conflicts and conflictError.
// PREVENTS: Port ranges colliding silently with single listeners or overlapping ranges.
func TestPortRangeOverlapIsAConflict(t *testing.T) {
	t.Run("overlapping ranges", func(t *testing.T) {
		endpoints := []ListenerEndpoint{
			{Service: "svc-a", Protocol: ProtocolTCP, IP: net.ParseIP("192.0.2.1"), Port: 8000, EndPort: 8010},
			{Service: "svc-b", Protocol: ProtocolTCP, IP: net.ParseIP("192.0.2.1"), Port: 8010, EndPort: 8020},
		}
		err := ValidateListenerConflicts(endpoints)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "svc-a")
		assert.Contains(t, err.Error(), "svc-b")
		assert.Contains(t, err.Error(), "192.0.2.1:8000-8010")
		assert.Contains(t, err.Error(), "192.0.2.1:8010-8020")
	})

	t.Run("single port inside range", func(t *testing.T) {
		endpoints := []ListenerEndpoint{
			{Service: "range-svc", Protocol: ProtocolTCP, IP: net.IPv4zero, Port: 8000, EndPort: 8010},
			{Service: "single-svc", Protocol: ProtocolTCP, IP: net.ParseIP("192.0.2.1"), Port: 8005},
		}
		err := ValidateListenerConflicts(endpoints)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "range-svc")
		assert.Contains(t, err.Error(), "single-svc")
		assert.Contains(t, err.Error(), "0.0.0.0:8000-8010")
		assert.Contains(t, err.Error(), "192.0.2.1:8005")
	})

	t.Run("dual-stack range error formats range", func(t *testing.T) {
		endpoints := []ListenerEndpoint{
			{Service: "wide-svc", Protocol: ProtocolTCP, IP: net.IPv6unspecified, Port: 9000, EndPort: 9005},
			{Service: "v4-svc", Protocol: ProtocolTCP, IP: net.ParseIP("192.0.2.1"), Port: 9002},
		}
		err := ValidateListenerConflicts(endpoints)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "wide-svc")
		assert.Contains(t, err.Error(), "v4-svc")
		assert.Contains(t, err.Error(), "[::]:9000-9005")
		assert.Contains(t, err.Error(), "ports 9000-9005")
	})

	t.Run("adjacent non-overlapping ranges", func(t *testing.T) {
		endpoints := []ListenerEndpoint{
			{Service: "svc-a", Protocol: ProtocolTCP, IP: net.ParseIP("192.0.2.1"), Port: 8000, EndPort: 8009},
			{Service: "svc-b", Protocol: ProtocolTCP, IP: net.ParseIP("192.0.2.1"), Port: 8010, EndPort: 8019},
		}
		assert.NoError(t, ValidateListenerConflicts(endpoints))
	})
}

// TestListenerContributorPanicsOnBadRegistration verifies compile-time
// registration defects fail fast.
// VALIDATES: RegisterListenerContributor rejects empty name, nil fn, and duplicate names.
// PREVENTS: Silent drop of listener contributors on programmer error.
func TestListenerContributorPanicsOnBadRegistration(t *testing.T) {
	noop := func(*Tree, *Schema) []ListenerEndpoint { return nil }
	assert.Panics(t, func() { RegisterListenerContributor("", noop) })
	assert.Panics(t, func() { RegisterListenerContributor("nil-fn-test", nil) })
	registerTestContributor(t, "dup-fn-test", noop)
	assert.Panics(t, func() { RegisterListenerContributor("dup-fn-test", noop) })
}
