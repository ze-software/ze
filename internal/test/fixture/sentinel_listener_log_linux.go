//go:build linux

// Design: docs/architecture/bgp/interface-event-reactions.md -- the listener start and stop lines the address watch logs.
// Related: plugin_fixture_scoped_peer_prefix_process_linux.go -- scoped-prefix sentinels.
// Related: plugin_fixture_rfc2545_condition_flip_linux.go -- RFC 2545 condition-flip sentinels.
package fixture

import (
	"bytes"
	"fmt"
	"io"
	"sync"
)

// sentinelListenerLog preserves daemon output and recognizes complete
// listener-start and listener-stop log lines of the BGP reactor for two
// configured loopback sentinel addresses. Safe for concurrent stdout/stderr
// copiers. Each line is bounded; a longer line fails the fixture.
type sentinelListenerLog struct {
	mu        sync.Mutex
	sink      io.Writer
	scenario  string    // Names the fixture in the overflow error.
	sentinels [2]string // The loopback addresses whose listeners are tracked.
	line      [16384]byte
	used      int
	listeners [2]bool
	removals  [2]bool
}

func (o *sentinelListenerLog) Write(data []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if _, err := o.sink.Write(data); err != nil {
		return 0, err
	}
	for _, value := range data {
		if value == '\n' {
			line := o.line[:o.used]
			if bytes.Contains(line, []byte(`msg="iface: address added, starting listeners"`)) {
				o.markSentinel(line, &o.listeners)
			}
			if bytes.Contains(line, []byte(`msg="iface: address removed, stopping listener"`)) {
				o.markSentinel(line, &o.removals)
			}
			o.used = 0
			continue
		}
		if o.used == len(o.line) {
			return 0, fmt.Errorf("%s daemon output exceeded bounded line length", o.scenario)
		}
		o.line[o.used] = value
		o.used++
	}
	return len(data), nil
}

// markSentinel sets the flag of each sentinel a BGP reactor line names.
// MUST be called with o.mu held.
func (o *sentinelListenerLog) markSentinel(line []byte, seen *[2]bool) {
	if !bytes.Contains(line, []byte("subsystem=bgp.reactor ")) {
		return
	}
	for index, sentinel := range o.sentinels {
		if bytes.Contains(line, []byte("address="+sentinel+" ")) {
			seen[index] = true
		}
	}
}

func (o *sentinelListenerLog) listener(index int) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.listeners[index]
}

func (o *sentinelListenerLog) removed(index int) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.removals[index]
}
