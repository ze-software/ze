package yang

import (
	"strings"
	"testing"
)

// TestBGPToolsSchemaOwnsDecodeEncode is the owner half of the self-containment
// invariant checked by internal/component/cmd/show/schema's
// TestShowSchemaHasNoBGPPluginCommands: the central show schema must NOT declare
// `show bgp decode`/`encode`, and this package MUST. Together they prove the
// surface moved rather than vanished. See ai/rules/plugins.md.
func TestBGPToolsSchemaOwnsDecodeEncode(t *testing.T) {
	for _, want := range []string{
		`ze:command "ze-bgp:show-decode"`,
		`ze:command "ze-bgp:show-encode"`,
		"container bgp",
		"container decode",
		"container encode",
	} {
		if !strings.Contains(ZeBGPToolsCmd.SourceText(), want) {
			t.Errorf("ze-bgp-tools-cmd.yang must declare %q so removing cmd/ze/bgp removes the show bgp decode/encode surface", want)
		}
	}
}
