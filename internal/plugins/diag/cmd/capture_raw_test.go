package cmd

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	bfdapi "github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	_ "github.com/ze-software/ze/internal/plugins/diag/yang" // Register the operator's command schema.
)

type fakeBFDRawCapture struct{ enabled bool }

func (f *fakeBFDRawCapture) EnableRawCapture()  { f.enabled = true }
func (f *fakeBFDRawCapture) DisableRawCapture() { f.enabled = false }
func (f *fakeBFDRawCapture) BFDRawCaptureSnapshot(int) []plugin.BGPRawCaptureEntry {
	return nil
}

// VALIDATES: the raw capture command accepts a BFD selector and starts the BFD provider.
// PREVENTS: the schema rejecting BFD or the handler treating it as a request for all protocols.
func TestDiagCaptureRawProtocolAcceptsBFD(t *testing.T) {
	model, err := configyang.DefaultLoader()
	require.NoError(t, err)
	defs := configyang.PathToArgDefs(model)["show capture raw"]
	require.NotEmpty(t, defs, "ze-diag-cmd must declare the raw capture arguments")
	_, err = command.ValidateArgs([]string{"action", "start", "protocol", "unknown"}, defs, nil)
	require.Error(t, err, "the command must reject an unknown protocol")
	validated, err := command.ValidateArgs([]string{"action", "start", "protocol", "bfd"}, defs, nil)
	require.NoError(t, err, "the operator must be able to request BFD capture alone")

	previous := bfdapi.RawCaptureProvider()
	t.Cleanup(func() { bfdapi.SetRawCaptureProvider(previous) })
	bfdapi.SetRawCaptureProvider(nil)
	resp, err := handleCaptureRaw(nil, validated)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status, "only an explicit BFD request refuses a missing BFD provider")
	require.Contains(t, resp.Error, "ze show bfd session")

	provider := &fakeBFDRawCapture{}
	bfdapi.SetRawCaptureProvider(provider)
	resp, err = handleCaptureRaw(nil, validated)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	require.True(t, provider.enabled, "BFD raw capture was not enabled")
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "capture start returned %T", resp.Data)
	require.Equal(t, []string{capBFD}, data["started"])
}

// TestCaptureRawBFDReadsProviderFromBFDAPI verifies capture-raw reaches the
// BFD capture through the provider the bfd plugin publishes in bfd/api, and
// answers today's not-loaded error when none is published.
//
// VALIDATES: AC-13: start and stop drive the bfdapi provider; dump with no
// provider reports "BFD plugin not loaded".
// PREVENTS: the diag command silently skipping BFD after the seam moved out
// of this package. Not parallel: it publishes a process-wide provider.
func TestCaptureRawBFDReadsProviderFromBFDAPI(t *testing.T) {
	t.Cleanup(func() { bfdapi.SetRawCaptureProvider(nil) })

	bfdapi.SetRawCaptureProvider(nil)
	resp, err := captureRawDump(nil, capBFD, "json", 0)
	if err != nil {
		t.Fatalf("dump without provider: %v", err)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("dump data = %T, want plugin.Map", resp.Data)
	}
	if data["bfd"] != "BFD plugin not loaded" {
		t.Fatalf("dump without provider: bfd = %v, want %q", data["bfd"], "BFD plugin not loaded")
	}

	fake := &fakeBFDRawCapture{}
	bfdapi.SetRawCaptureProvider(fake)
	if _, err := captureRawStart(nil, capBFD); err != nil {
		t.Fatalf("start: %v", err)
	}
	if !fake.enabled {
		t.Fatal("start did not enable the provider published in bfd/api")
	}
	if _, err := captureRawStop(nil, capBFD); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if fake.enabled {
		t.Fatal("stop did not disable the provider published in bfd/api")
	}
}

// TestCaptureRawStartRefusesAProtocolThatDidNotStart proves an explicitly
// named protocol whose capture cannot start answers an error naming why and
// the command to check, never done with an empty started list. Method: start
// bgp with no reactor and bfd with no published provider, then read the
// response status and error text.
func TestCaptureRawStartRefusesAProtocolThatDidNotStart(t *testing.T) {
	t.Cleanup(func() { bfdapi.SetRawCaptureProvider(nil) })
	bfdapi.SetRawCaptureProvider(nil)

	for protocol, command := range map[string]string{capBGP: "ze show bgp peer", capBFD: "ze show bfd session"} {
		resp, err := captureRawStart(nil, protocol)
		if err != nil {
			t.Fatalf("%s: %v", protocol, err)
		}
		if resp.Status != plugin.StatusError {
			t.Fatalf("%s: status %q with data %v, want an error: nothing started", protocol, resp.Status, resp.Data)
		}
		if !strings.Contains(resp.Error, command) {
			t.Fatalf("%s: error %q does not name %q", protocol, resp.Error, command)
		}
	}
}
