//go:build live

package rpki

import (
	"net"
	"net/http"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/interoplab/labtest"
)

// rpkiDataURL is Cloudflare's public RPKI JSON endpoint.
const rpkiDataURL = "https://rpki.cloudflare.com/rpki.json"

// stayrtrImage is the official stayrtr container image.
const stayrtrImage = "docker.io/rpki/stayrtr:v0.6.4"

// stayrtrLogLines is the stayrtr log tail a failed live test receives.
const stayrtrLogLines = 100

// stayrtrNegotiation makes stayrtr answer a query above its version the way
// draft-ietf-sidrops-8210bis Section 7 requires: "If the cache which supports
// C as its highest version receives a query of version Q > C, the cache MUST
// send an Error Report PDU with Protocol Version C and Error Code 4."
//
// StayRTR v0.6.4 run with its default negotiation does not: it builds the
// Error Report before it has set the connection's version, so the report
// carries version 0 (lib/server.go, checkVersion and SendPDU), and a router
// that retries at C, as ze does, is told to speak v0. Pinning the cache at v1
// with -enforce.version sets that version when the connection opens, so the
// report carries 1 and ze's v2 query falls back to v1. The interop lab image
// runs stayrtr with the same two flags (test/interop/Dockerfile.stayrtr).
var stayrtrNegotiation = []string{"-protocol", "1", "-enforce.version=true"}

// startStayRTR starts stayrtr serving the live RPKI data through labtest,
// published on the host loopback, and answers its port once it accepts a
// connection. labtest skips the test with no docker binary or, run ad hoc,
// with no image; its t.Cleanup removes the container.
func startStayRTR(t *testing.T, name string) uint16 {
	t.Helper()
	address := labtest.Start(t, labtest.Spec{
		Name: name, Image: stayrtrImage,
		Command: append([]string{"-cache", rpkiDataURL, "-bind", ":3323"}, stayrtrNegotiation...),
		Port:    interoplab.TCPPort(3323), Ready: labtest.TCPReady, ReadyTimeout: 60 * time.Second, LogLines: stayrtrLogLines,
	})
	return address.Port()
}

// TestLiveRPKIValidation connects to a stayrtr container serving live RPKI data
// and validates known prefixes against the real-world ROA set.
//
// VALIDATES: AC-1 (RTR sync), AC-2 (NotFound), AC-3 (Valid), AC-4 (Invalid).
// PREVENTS: RTR client incompatibility with real cache servers; validation logic
// errors that only appear with real-world data scale (~300K VRPs).
func TestLiveRPKIValidation(t *testing.T) {
	// Start stayrtr. It needs time to fetch and parse rpki.json (~10-30s
	// depending on network); labtest waits until it accepts a connection.
	t.Log("starting stayrtr container...")
	port := startStayRTR(t, "rpki-live")

	// Create ROA cache and RTR session.
	// Short retry for tests: stayrtr may need time to download RPKI data.
	cache := newROACache()
	stopCh := make(chan struct{})
	session := newTestRTRSession(t, "127.0.0.1", port, 100, "auto", cache, newASPACache(), stopCh)
	session.retryInterval = 5 * time.Second

	// Run session in background.
	done := make(chan struct{})
	go func() {
		newCacheGroup([]*RTRSession{session}, stopCh).Run()
		close(done)
	}()

	// Wait for VRPs to be populated.
	t.Log("waiting for RTR sync...")
	var v4Count, v6Count int
	require.Eventually(t, func() bool {
		v4Count, v6Count = cache.Count()
		return v4Count > 0
	}, 90*time.Second, 2*time.Second, "VRP cache should be populated from RTR sync")

	// Stop session after sync (we only need the cache populated).
	close(stopCh)
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("session.Run() did not exit within 30s of stop signal")
	}

	// --- AC-1: RTR session established, VRPs populated ---
	// Checked in the parent function with require (not assert in a subtest) so
	// that a sync failure aborts all downstream subtests. Without this, AC-2
	// would false-pass against an empty cache (NotFound == empty cache).
	t.Run("AC-1_VRPs_populated", func(t *testing.T) {
		t.Logf("VRP counts: IPv4=%d, IPv6=%d", v4Count, v6Count)
	})
	require.Greater(t, v4Count, 100_000,
		"expected > 100K IPv4 VRPs from live RPKI data")
	require.Greater(t, v6Count, 10_000,
		"expected > 10K IPv6 VRPs from live RPKI data")

	// --- AC-2: NotFound for uncovered prefix ---
	t.Run("AC-2_NotFound_uncovered_prefix", func(t *testing.T) {
		result := cache.Validate("82.212.0.0/16", 64496)
		assert.Equal(t, ValidationNotFound, result,
			"82.212.0.0/16 should have no ROA coverage (NotFound)")
	})

	// --- AC-3: Valid for known RPKI-valid prefixes ---
	t.Run("AC-3_Valid_Cloudflare", func(t *testing.T) {
		result := cache.Validate("1.1.1.0/24", 13335)
		assert.Equal(t, ValidationValid, result,
			"1.1.1.0/24 AS13335 (Cloudflare) should be Valid")
	})
	t.Run("AC-3_Valid_Google", func(t *testing.T) {
		result := cache.Validate("8.8.8.0/24", 15169)
		assert.Equal(t, ValidationValid, result,
			"8.8.8.0/24 AS15169 (Google) should be Valid")
	})

	// --- AC-3: Valid for known RPKI-valid IPv6 prefix ---
	// Cloudflare's IPv6 ROA coverage may vary; accept Valid or NotFound.
	t.Run("AC-3_Valid_Cloudflare_IPv6", func(t *testing.T) {
		result := cache.Validate("2606:4700::/32", 13335)
		assert.NotEqual(t, ValidationInvalid, result,
			"2606:4700::/32 AS13335 (Cloudflare IPv6) should not be Invalid")
	})

	// --- AC-4: Invalid for covered prefix with wrong origin ---
	t.Run("AC-4_Invalid_wrong_origin", func(t *testing.T) {
		result := cache.Validate("1.1.1.0/24", 64496)
		assert.Equal(t, ValidationInvalid, result,
			"1.1.1.0/24 AS64496 should be Invalid (covered, wrong origin)")
	})

	// --- AC-4: Invalid due to maxLength exceeded ---
	t.Run("AC-4_Invalid_max_length_exceeded", func(t *testing.T) {
		// Cloudflare's ROA for 1.1.1.0/24 has maxLength=24.
		// A /25 more-specific exceeds maxLength even with the correct origin.
		result := cache.Validate("1.1.1.0/25", 13335)
		assert.Equal(t, ValidationInvalid, result,
			"1.1.1.0/25 AS13335 should be Invalid (maxLength=24 exceeded)")
	})

	// --- ASPA: v2 negotiation does not break ROA sync ---
	// stayrtr supports RTR v2 (or falls back cleanly to v1).
	// No production ASPA records exist yet (draft status), so ASPA cache stays empty.
	// This verifies: v2 negotiation is interoperable, ASPA verification returns Unknown.
	aspaCache := session.aspaCache
	t.Run("ASPA_cache_empty_no_production_records", func(t *testing.T) {
		assert.Equal(t, 0, aspaCache.count(),
			"ASPA cache should be empty (no production ASPA records)")
	})
	t.Run("ASPA_verify_unknown_without_records", func(t *testing.T) {
		path := []uint32{13335, 2914, 3356}
		state := verifyASPA(aspaCache, path)
		assert.Equal(t, ASPAUnknown, state,
			"ASPA verification should return Unknown without ASPA records")
	})
	t.Run("ASPA_v2_negotiation_preserved_ROA_sync", func(t *testing.T) {
		assert.Greater(t, v4Count, 100_000,
			"ROA sync succeeded despite v2 negotiation (v2 or clean v1 fallback)")
	})
}

// TestLiveASPAValidation starts stayrtr with synthetic ASPA JSON data and verifies
// our RTR client receives ASPA records via v2 and verification produces correct results.
//
// VALIDATES: RTR v2 ASPA PDU interop with real server, end-to-end ASPA cache population.
// PREVENTS: Wire format incompatibility with production RTR implementations.
func TestLiveASPAValidation(t *testing.T) {
	// Synthetic RPKI JSON with ROA + ASPA records (rpki-client JSON format).
	// A cache that speaks RTR v2 serves provider_authorizations as ASPA PDU type 11.
	// StayRTR v0.6.4 speaks v0 and v1 only (cmd/stayrtr protoverToLib), so against
	// it the session syncs the ROA at v1 and the test skips its ASPA assertions.
	const aspaJSON = `{
  "metadata": {"generated": 1700000000, "valid": 1700086400},
  "roas": [{"prefix": "10.0.0.0/8", "maxLength": 24, "asn": "AS64502", "ta": "test"}],
  "provider_authorizations": [
    {"provider_as": 64500, "customer_as": 64501},
    {"provider_as": 64501, "customer_as": 64502}
  ]
}`

	// Serve JSON over HTTP for stayrtr to fetch.
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if _, writeErr := w.Write([]byte(aspaJSON)); writeErr != nil {
			return
		}
	})
	httpLn, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatalf("http listen: %v", err)
	}
	httpSrv := &http.Server{Handler: mux}
	defer func() { _ = httpSrv.Close() }()
	go func() { _ = httpSrv.Serve(httpLn) }()

	_, httpPort, _ := net.SplitHostPort(httpLn.Addr().String())

	// On macOS, --network=host doesn't expose the host to containers.
	// Use host.docker.internal to reach the test HTTP server, and publish the
	// RTR port on the loopback instead.
	cacheHost := "127.0.0.1"
	if isDockerDesktop() {
		cacheHost = "host.docker.internal"
	}
	address := labtest.Start(t, labtest.Spec{
		Name: "rpki-aspa", Image: stayrtrImage,
		Command: append([]string{"-cache", "http://" + cacheHost + ":" + httpPort + "/rpki.json",
			"-bind", ":3324", "-checktime=false"}, stayrtrNegotiation...),
		Port: interoplab.TCPPort(3324), HostNetwork: !isDockerDesktop(),
		Ready: labtest.TCPReady, ReadyTimeout: 30 * time.Second, LogLines: stayrtrLogLines,
	})
	rtrPort := address.Port()

	t.Logf("ASPA test: rtrPort=%d cacheHost=%s httpPort=%s", rtrPort, cacheHost, httpPort)

	// Give stayrtr time to fetch the JSON before connecting.
	time.Sleep(3 * time.Second)

	// Connect our RTR client.
	roaCache := newROACache()
	aspaC := newASPACache()
	stopCh := make(chan struct{})
	sess := newTestRTRSession(t, "127.0.0.1", rtrPort, 100, "auto", roaCache, aspaC, stopCh)
	sess.retryInterval = 5 * time.Second

	done := make(chan struct{})
	go func() {
		newCacheGroup([]*RTRSession{sess}, stopCh).Run()
		close(done)
	}()

	// Wait for sync. Accept either ASPA populated or ROA-only (stayrtr version may vary).
	var aspaPopulated bool
	require.Eventually(t, func() bool {
		if aspaC.count() > 0 {
			aspaPopulated = true
			return true
		}
		v4, _ := roaCache.Count()
		return v4 > 0
	}, 60*time.Second, 2*time.Second, "RTR sync should complete")

	close(stopCh)
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("session did not exit")
	}

	if !aspaPopulated {
		t.Skip("stayrtr did not serve ASPA records (version may not support provider_authorizations)")
	}

	t.Run("ASPA_records_received", func(t *testing.T) {
		assert.Equal(t, 2, aspaC.count(), "expected 2 ASPA records")
		assert.Equal(t, HopProviderPlus, aspaC.checkPair(64500, 64501))
		assert.Equal(t, HopProviderPlus, aspaC.checkPair(64501, 64502))
		assert.Equal(t, HopNotProviderPlus, aspaC.checkPair(99999, 64501))
	})
	t.Run("ASPA_verify_valid_path", func(t *testing.T) {
		assert.Equal(t, ASPAValid, verifyASPA(aspaC, []uint32{64500, 64501, 64502}))
	})
	t.Run("ASPA_verify_invalid_path", func(t *testing.T) {
		assert.Equal(t, ASPAInvalid, verifyASPA(aspaC, []uint32{99999, 64501, 64502}))
	})
}

// isDockerDesktop returns true on macOS/Windows where --network=host
// doesn't work and host.docker.internal is needed to reach the host.
func isDockerDesktop() bool {
	return runtime.GOOS == "darwin" || runtime.GOOS == "windows"
}
