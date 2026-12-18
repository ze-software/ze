// Design: docs/architecture/rib/unified-locrib.md — living show rib bgp / | advertised / show rib <p> spellings.
// Related: doctor_codes.go, doctor_runtime.go, rib_commands.go, rib_inject.go, rib_pipeline_covering.go.

package rib

import (
	"bytes"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// retiredRIBSpelling matches any retired `show bgp rib` or `| sent` spelling
// (excluding the living `| sent-received` scope) that AC-8 requires replaced
// across bgp-rib's production source and YANG.
var retiredRIBSpelling = regexp.MustCompile(`(?i)show bgp rib|\|\s*sent(?:$|[^a-zA-Z0-9_-])`)

// TestRIBTextsNameLivingSpellings proves no production Go or YANG file under
// internal/component/bgp/plugins/rib/ retains retired `show bgp rib` or
// `| sent` spellings, and that key operator fixes name living `show rib bgp`
// and `show rib <protocol>` lines with every `| limit` before every view.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-8.
// PREVENTS: operator refusals, doctor fixes, comments, or YANG descriptions
// directing operators to deleted `show bgp rib` or `| sent` commands.
func TestRIBTextsNameLivingSpellings(t *testing.T) {
	var hits []string
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		ext := filepath.Ext(path)
		if ext != ".go" && ext != ".yang" {
			return nil
		}
		if strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		// Skip generated Go files (e.g. yang/compiled.go); the source .yang
		// files are checked directly above.
		if ext == ".go" && bytes.HasPrefix(data, []byte("// Code generated")) {
			return nil
		}
		for i, line := range strings.Split(string(data), "\n") {
			if retiredRIBSpelling.MatchString(line) {
				hits = append(hits, filepath.ToSlash(path)+":"+strconv.Itoa(i+1)+": "+strings.TrimSpace(line))
			}
		}
		return nil
	})
	require.NoError(t, err)
	assert.Empty(t, hits, "retired RIB spellings found in production files:\n%s", strings.Join(hits, "\n"))

	assert.Equal(t, "ze show rib bgp", fixShowBGPRIB)
	assert.Equal(t, "ze show rib bgp | status", fixShowRIBStatus)
	assert.Equal(t, "ze show rib bgp", receivedDropFix)
	assert.Contains(t, unresolvedNextHopDoctorFix, "ze show rib bgp")
	assert.Contains(t, unresolvedSRv6SIDDoctorFix, "ze show rib bgp")

	protoErr := refuseProtocolScope("bmp", "advertised")
	require.Error(t, protoErr)
	assert.Contains(t, protoErr.Error(), "show rib bmp")
	assert.NotContains(t, protoErr.Error(), "show bgp rib")

	addr := netip.MustParseAddr("10.0.0.1")
	pfx := netip.MustParsePrefix("10.0.0.0/24")
	assert.Contains(t, refuseCoveringScope(addr).reason.Error(), "show rib bgp | limit covering 10.0.0.1 | received")
	assert.Contains(t, refuseExactScope(pfx).reason.Error(), "show rib bgp | limit exact 10.0.0.0/24 | received")
	assert.Contains(t, refuseLongestMatchScope(addr).reason.Error(), "show rib bgp | limit longest-match 10.0.0.1 | received")
}
