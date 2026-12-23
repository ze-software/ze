// Design: docs/architecture/provisioning/dhcp-server.md -- a device name longer than Linux allows is refused

package dhcpserver

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
)

// TestBindListenersRefusesALongDeviceName resolves a listen-interface to a VLAN
// whose device name Linux would cut to enp129s0f0np0.1, another VLAN. The
// resolver answers the name, or the backend refuses its length first.
//
// VALIDATES: nothing is bound at boot or on a reload, and the refusal gives the
// length and does not blame the selector.
// PREVENTS: DHCP leases handed out on a VLAN nobody named.
// MUTATION: remove the iface.LongListenDevice call from listenInterface.
func TestBindListenersRefusesALongDeviceName(t *testing.T) {
	const long = "enp129s0f0np0.1000"
	for _, tc := range []struct {
		name    string
		resolve func(string) (string, error)
	}{
		{"resolved", func(string) (string, error) { return long, nil }},
		{"refused by the backend", func(name string) (string, error) {
			return "", fmt.Errorf("iface: interface %q: %w", name, iface.ValidateIfaceName(long))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stubResolver(t, nil) // restores the resolver at the end
			dhcpResolveDevice = tc.resolve
			bound := recordListen(t)
			recordServe(t)
			log, _ := captureLogger()
			cfg := serverConfig{Enabled: true, ListenInterfaces: []string{"lan.1000"}}

			listeners, err := bindListeners(cfg, nil, log, false)
			if err != nil {
				t.Fatalf("boot bind: %v", err)
			}
			if len(listeners) != 0 {
				t.Errorf("boot bound %+v, want nothing", listeners)
			}
			_, err = bindListeners(cfg, nil, log, true)
			if err == nil {
				t.Fatal("a reload onto a device name Linux would cut succeeded")
			}
			for _, want := range []string{`"` + long + `" has 18 bytes`, "Linux allows 15", "service dhcp-server listen-interface"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal does not say %q: %v", want, err)
				}
			}
			if strings.Contains(err.Error(), "selector") {
				t.Errorf("the refusal blames the selector: %v", err)
			}
			if len(*bound) != 0 {
				t.Errorf("dhcpListen was asked for %q, want no bind", *bound)
			}
		})
	}
}
