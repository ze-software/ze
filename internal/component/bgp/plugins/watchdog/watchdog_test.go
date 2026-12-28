package watchdog

import (
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: Text state event parsing extracts peer address and state
// PREVENTS: State events silently ignored or wrong peer extracted

func TestParseStateEvent(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantAddr string
		wantSt   string
	}{
		{
			name:     "state up",
			input:    "peer 10.0.0.1 remote as 65001 state up\n",
			wantAddr: "10.0.0.1",
			wantSt:   "up",
		},
		{
			name:     "state down",
			input:    "peer 10.0.0.2 remote as 65002 state down",
			wantAddr: "10.0.0.2",
			wantSt:   "down",
		},
		{
			name:     "state connected",
			input:    "peer 10.0.0.1 remote as 65001 state connected\n",
			wantAddr: "10.0.0.1",
			wantSt:   "connected",
		},
		{
			name:     "empty string",
			input:    "",
			wantAddr: "",
			wantSt:   "",
		},
		{
			name:     "not a peer event",
			input:    "update direction received\n",
			wantAddr: "",
			wantSt:   "",
		},
		{
			name:     "too short",
			input:    "peer 10.0.0.1\n",
			wantAddr: "",
			wantSt:   "",
		},
		{
			name:     "no state token",
			input:    "peer 10.0.0.1 remote as 65001\n",
			wantAddr: "",
			wantSt:   "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			addr, st, _, token := parseStateEvent(tt.input)
			if addr != tt.wantAddr {
				t.Errorf("addr = %q, want %q", addr, tt.wantAddr)
			}
			if st != tt.wantSt {
				t.Errorf("state = %q, want %q", st, tt.wantSt)
			}
			if token != 0 {
				t.Errorf("initial replay = %d, want 0 for a tokenless event", token)
			}
		})
	}
}

// Text transport preserves the full decimal token and rejects malformed values.
func TestParseStateEventReplayToken(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input string
		token uint64
		valid bool
	}{
		{"captured", "initial-replay 18446744073709551615", ^uint64(0), true},
		{"missing", "", 0, true},
		{"zero", "initial-replay 0", 0, true},
		{"malformed", "initial-replay nope", 0, false},
		{"overflow", "initial-replay 18446744073709551616", 0, false},
		{"truncated", "initial-replay", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peer, state, _, token := parseStateEvent("peer 192.0.2.1 remote as 65001 state up " + tc.input)
			if tc.valid {
				if peer != "192.0.2.1" || state != "up" || token != tc.token {
					t.Fatalf("parsed (%q, %q, %d), want peer up with token %d", peer, state, token, tc.token)
				}
			} else if peer != "" {
				t.Fatalf("malformed event accepted for peer %q", peer)
			}
		})
	}
}

// VALIDATES: Named-instance peer state events (structured and text) are ignored
// by default-only bgp-watchdog, while default-instance events still dispatch.
// PREVENTS: Named VRF peer sessions triggering `plugin session ready` refusals
// (`doctor-bgp-session-ready-failed`) on default-only watchdog.
func TestNonDefaultInstanceEventsIgnored(t *testing.T) {
	if peer, _, _, _ := parseStateEvent("peer 198.51.100.2 remote as 65010 state up network-instance red initial-replay 46\n"); peer != "" {
		t.Fatalf("named-instance text event accepted for peer %q, want ignored", peer)
	}
	if peer, _, _, _ := parseStateEvent("peer 198.51.100.2 remote as 65010 state up network-instance\n"); peer != "" {
		t.Fatalf("truncated network-instance text event accepted for peer %q, want ignored", peer)
	}
	peer, st, _, tok := parseStateEvent("peer 192.0.2.2 remote as 65001 state up network-instance default initial-replay 11\n")
	if peer != "192.0.2.2" || st != "up" || tok != 11 {
		t.Fatalf("default text event parsed (%q, %q, %d), want (192.0.2.2, up, 11)", peer, st, tok)
	}

	var readyCalls []string
	srv := newWatchdogServer(nil, func(p string, tok uint64) {
		readyCalls = append(readyCalls, p)
	})
	dispatchStructuredStateEvents(srv, []any{
		&rpc.StructuredEvent{PeerAddress: "198.51.100.2", NetworkInstance: "red", State: rpc.SessionStateUp, InitialReplay: 46},
		&rpc.StructuredEvent{PeerAddress: "192.0.2.2", NetworkInstance: "", State: rpc.SessionStateUp, InitialReplay: 12},
	})
	if len(readyCalls) != 1 || readyCalls[0] != "192.0.2.2" {
		t.Fatalf("readyCalls = %v, want only [192.0.2.2]", readyCalls)
	}
}
