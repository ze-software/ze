package plugin

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// asn4Caps declares capability code 65 after an ordinary one, so a refusal that
// kept the earlier entry would show in the store.
func asn4Caps(payload string, peers ...string) *PluginCapabilities {
	return &PluginCapabilities{PluginName: "p", Capabilities: []PluginCapability{
		{Code: 64, Encoding: rpc.CapEncodingHex, Payload: "0078", Peers: peers},
		{Code: 65, Encoding: rpc.CapEncodingHex, Payload: payload, Peers: peers},
	}}
}

// VALIDATES: a plugin that declares capability code 65 is refused at startup, at
// a restart and at a reload, for every peer or for one, whatever AS it carries,
// and none of its declaration reaches the store.
// PREVENTS: a second Four-octet AS capability in Ze's OPEN, claiming AS 0 or an
// AS the session is not configured with.
func TestPluginCannotDeclareFourOctetAS(t *testing.T) {
	for _, tc := range []struct {
		name    string
		payload string
		peers   []string
	}{
		{name: "AS 0 for every peer", payload: "00000000"},
		{name: "AS 0 for one peer", payload: "00000000", peers: []string{"192.0.2.1"}},
		{name: "AS 65001 for every peer", payload: "0000fde9"},
		{name: "AS 65001 for one peer", payload: "0000fde9", peers: []string{"192.0.2.1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ci := NewCapabilityInjector()
			candidate := map[string]*PluginCapabilities{"p": asn4Caps(tc.payload, tc.peers...)}
			for rail, err := range map[string]error{
				"add":     ci.AddPluginCapabilities(asn4Caps(tc.payload, tc.peers...)),
				"replace": ci.ReplacePluginCapabilities(candidate),
				"check":   ci.CheckReplacePluginCapabilities(candidate),
			} {
				if err == nil {
					t.Errorf("%s accepted a declaration of capability code 65", rail)
					continue
				}
				if _, ok := errors.AsType[*opererr.Error](err); !ok {
					t.Errorf("%s answered %T, want an operator error with a fix", rail, err)
				}
				if !strings.Contains(err.Error(), `plugin "p" declares capability code 65`) {
					t.Errorf("%s refusal does not name the plugin and the code: %v", rail, err)
				}
			}
			if got := ci.AllCapabilities(); len(got) != 0 {
				t.Errorf("a refused declaration left %+v in the store", got)
			}
		})
	}
}
