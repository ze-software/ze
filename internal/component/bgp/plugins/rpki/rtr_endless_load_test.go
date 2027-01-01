// Design: docs/architecture/plugin/rib-storage-design.md -- RTR session lifecycle
// Related: rtr_session.go -- readLoop, whose whole load is bounded

package rpki

import (
	"errors"
	"net"
	"testing"
	"time"
)

// endlessCache answers every read with Serial Notify PDUs and never ends.
type endlessCache struct {
	net.Conn
	pdu       []byte
	at        int
	deadlines []time.Time
}

func (c *endlessCache) Read(b []byte) (int, error) {
	n := copy(b, c.pdu[c.at:])
	c.at = (c.at + n) % len(c.pdu)
	return n, nil
}

func (c *endlessCache) SetReadDeadline(t time.Time) error {
	if len(c.deadlines) < 2 {
		c.deadlines = append(c.deadlines, t)
	}
	return nil
}

// VALIDATES: a load ends after rtrLoadPDUsMax PDUs, and no PDU moves its end past
// rtrLoadMax.
// PREVENTS: a cache that sends Serial Notify for ever keeping the router from the
// next cache of the group.
func TestAnEndlessLoadEnds(t *testing.T) {
	// Serial Notify: version 1, type 0, session 0, length 12, serial 1.
	conn := &endlessCache{pdu: []byte{1, 0, 0, 0, 0, 0, 0, 12, 0, 0, 0, 1}}
	session := newRTRSession("192.0.2.8", 323, 1, "", newROACache(), newASPACache(), make(chan struct{}))
	start := time.Now()
	if err := session.readLoop(conn); !errors.Is(err, errRtrLoadTooLong) {
		t.Fatalf("the endless load ended with %v", err)
	}
	for _, deadline := range conn.deadlines {
		if left := deadline.Sub(start); left > rtrLoadMax+time.Minute {
			t.Errorf("a read may wait %s, past the %s of the whole load", left, rtrLoadMax)
		}
	}
}
