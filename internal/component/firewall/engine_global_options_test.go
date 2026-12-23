// Design: docs/architecture/firewall/README.md -- the global options that Ze sends as sysctl defaults
// Related: engine.go -- emitGlobalOptionsSysctlDefaults

package firewall

import (
	"testing"

	"github.com/stretchr/testify/require"

	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// optionsBus records each event as its type and its payload.
type optionsBus struct{ sent [][2]string }

func (b *optionsBus) Emit(_, eventType string, payload any) (int, error) {
	text, _ := payload.(string) // Another type is recorded as "", which no test expects.
	b.sent = append(b.sent, [2]string{eventType, text})
	return 1, nil
}

func (b *optionsBus) Subscribe(_, _ string, _ func(any)) func() { return func() {} }

// VALIDATES: a reload names in its clear event the keys that it sends after it, and only those.
// A start clears nothing.
// PREVENTS: a kernel that has the value from before Ze for a moment at each firewall commit.
// MUTATION: removing Next from the clear payload turns "reload" red.
func TestGlobalOptionsNameTheKeysThatComeNext(t *testing.T) {
	const options = `{"firewall":{"global-options":{"syn-cookies":"enable","all-ping":"enable"}}}`
	echo := [2]string{sysctlevents.EventDefault, `{"key":"net.ipv4.icmp_echo_ignore_all","value":"0","source":"firewall:global-options"}`}
	cookies := [2]string{sysctlevents.EventDefault, `{"key":"net.ipv4.tcp_syncookies","value":"1","source":"firewall:global-options"}`}
	for name, tt := range map[string]struct {
		config string
		reload bool
		want   [][2]string
	}{
		"start": {options, false, [][2]string{echo, cookies}},
		"reload": {options, true, [][2]string{
			{sysctlevents.EventClearSourceDefaults, `{"source":"firewall:global-options","next":["net.ipv4.icmp_echo_ignore_all","net.ipv4.tcp_syncookies"]}`},
			echo, cookies,
		}},
		"options gone": {`{"firewall":{}}`, true, [][2]string{
			{sysctlevents.EventClearSourceDefaults, `{"source":"firewall:global-options"}`},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			bus := &optionsBus{}
			emitGlobalOptionsSysctlDefaults(bus, tt.config, tt.reload, slogutil.DiscardLogger())
			require.Equal(t, tt.want, bus.sent)
		})
	}
}
