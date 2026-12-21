//go:build linux

// VALIDATES: spec-ospf-ext-16 -- each /proc/net/xfrm_stat counter of an RFC 4552 §3/§4
// silent discard reaches ze_ospfv3_ipsec_kernel_drops_total under the reason that names
// the fault, and no other counter does.
// PREVENTS: an unprotected OSPFv3 packet that no reason counts, a mapped name the kernel
// does not have, and a mis-parsed procfs line that inflates or loses drops.
package ospf

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/metrics"
)

// xfrmStatLinux73 is /proc/net/xfrm_stat as Linux 7.3 prints it, every field included.
// Each inbound counter holds its own power of two, so a sum names the counters in it.
const xfrmStatLinux73 = `XfrmInError             	1
XfrmInBufferError       	2
XfrmInHdrError          	4
XfrmInNoStates          	8
XfrmInStateProtoError   	16
XfrmInStateModeError    	32
XfrmInStateSeqError     	64
XfrmInStateExpired      	128
XfrmInStateMismatch     	256
XfrmInStateInvalid      	512
XfrmInTmplMismatch      	1024
XfrmInNoPols            	2048
XfrmInPolBlock          	4096
XfrmInPolError          	8192
XfrmOutError            	7
XfrmOutBundleGenError   	7
XfrmOutBundleCheckError 	7
XfrmOutNoStates         	7
XfrmOutStateProtoError  	7
XfrmOutStateModeError   	7
XfrmOutStateSeqError    	7
XfrmOutStateExpired     	7
XfrmOutPolBlock         	7
XfrmOutPolDead          	7
XfrmOutPolError         	7
XfrmFwdHdrError         	7
XfrmOutStateInvalid     	7
XfrmAcquireError        	7
XfrmOutStateDirError    	7
XfrmInStateDirError     	16384
XfrmInIptfsError        	32768
XfrmOutNoQueueSpace     	7
XfrmFrag6Queued         	7
`

// xfrmStatFile points the reader at a file with content, and returns its path.
func xfrmStatFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "xfrm_stat")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	old := xfrmStatPath
	xfrmStatPath = path
	t.Cleanup(func() { xfrmStatPath = old })
	return path
}

func TestReadXfrmDrops(t *testing.T) {
	xfrmStatFile(t, xfrmStatLinux73)

	drops, err := readXfrmDropsPlatform()
	require.NoError(t, err)
	assert.Equal(t, map[string]uint64{
		"unprotected": 1024,    // XfrmInTmplMismatch
		"no-sa":       8 + 512, // XfrmInNoStates and XfrmInStateInvalid
		"auth-failed": 16,      // XfrmInStateProtoError
		"replayed":    64,      // XfrmInStateSeqError
		"sa-mismatch": 256,     // XfrmInStateMismatch
		"no-policy":   2048,    // XfrmInNoPols
	}, drops)
}

// TestXfrmDropReasonsNameKernelCounters refuses a mapped name the kernel never prints:
// such an entry counts nothing, and says nothing about it.
func TestXfrmDropReasonsNameKernelCounters(t *testing.T) {
	printed := map[string]bool{}
	for line := range strings.Lines(xfrmStatLinux73) {
		printed[strings.Fields(line)[0]] = true
	}
	for counter := range xfrmDropReasons {
		assert.True(t, printed[counter], "%s is not a counter of /proc/net/xfrm_stat", counter)
	}
}

// TestSampleKernelDropsCountsUnprotectedPackets reads the metric an operator scrapes. Two
// unprotected packets arrive between two samples, and only the unprotected reason moves.
func TestSampleKernelDropsCountsUnprotectedPackets(t *testing.T) {
	path := xfrmStatFile(t, "XfrmInTmplMismatch      \t3\nXfrmInNoPols            \t0\n")
	reg := metrics.NewPrometheusRegistry()
	inst := newIPsecInstaller(reg, nil)

	scrape := func() string {
		rec := httptest.NewRecorder()
		reg.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
		return rec.Body.String()
	}
	const series = `ze_ospfv3_ipsec_kernel_drops_total{interface="",reason="`

	inst.sampleKernelDrops()
	assert.Contains(t, scrape(), series+`unprotected"} 3`+"\n")

	require.NoError(t, os.WriteFile(path, []byte("XfrmInTmplMismatch      \t5\nXfrmInNoPols            \t0\n"), 0o600))
	inst.sampleKernelDrops()
	got := scrape()
	assert.Contains(t, got, series+`unprotected"} 5`+"\n")
	assert.NotContains(t, got, series+`no-policy"`, "an unprotected packet is not a missing policy")
}
