package ppp

import (
	"bytes"
	"testing"
	"time"
)

// VALIDATES: a frame reaches the session in the form its channel reader gives,
// with Address and Control removed and the Protocol field in full.
func TestFrameQueueHandNormalizesTheFrame(t *testing.T) {
	want := []byte{0xC0, 0x21, 1, 7, 0, 4}
	ipcp := []byte{0x80, 0x21, 5, 7, 0, 4}
	ipv4 := []byte{0x00, 0x21, 0x45}
	for _, tc := range []struct {
		name        string
		frame, want []byte
	}{
		{"address and control", append([]byte{0xFF, 0x03}, want...), want},
		{"address and control left out", want, want},
		{"network control protocol", ipcp, ipcp},
		{"compressed protocol", []byte{0x21, 0x45}, ipv4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			queue := NewFrameQueue()
			if !queue.Hand(tc.frame) {
				t.Fatal("the queue refused a valid frame")
			}
			if got := <-queue.frames; !bytes.Equal(got, tc.want) {
				t.Fatalf("frame = %x, want %x", got, tc.want)
			}
		})
	}
}

// VALIDATES: a frame the queue cannot take is refused at once: the caller is
// the reactor, and the peer controls how many frames arrive.
func TestFrameQueueHandRefusesWithoutBlocking(t *testing.T) {
	frame := []byte{0xC0, 0x21, 1, 7, 0, 4}
	queue := NewFrameQueue()
	for _, bad := range [][]byte{nil, {}, {0xFF, 0x03}, {0xC0}, make([]byte, MaxFrameBufLen+1)} {
		if queue.Hand(bad) {
			t.Fatalf("the queue took a frame of %d octets", len(bad))
		}
	}
	for range frameQueueDepth {
		if !queue.Hand(frame) {
			t.Fatal("the queue refused a frame before it was full")
		}
	}
	if queue.Hand(frame) {
		t.Fatal("a full queue took a frame")
	}
	queue.close()
	queue.close()
	<-queue.frames
	if queue.Hand(frame) {
		t.Fatal("a closed queue took a frame")
	}
}

// VALIDATES: the peer's first Configure-Request is answered when it reached the
// transport before the session existed. PREVENTS: a wait for the peer's LCP
// restart timer on each connect.
func TestSessionAnswersAFrameHandedBeforeItStarts(t *testing.T) {
	ch := newSeamFrameChannel()
	driver := NewProductionDriver(discardLogger())
	if err := driver.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Stop)
	attempt, err := NewSessionAttempt("l2tp-early", ch)
	if err != nil {
		t.Fatal(err)
	}
	var buf [64]byte
	off := WriteFrame(buf[:], 0, ProtoLCP, nil)
	off += WriteLCPPacket(buf[:], off, LCPConfigureRequest, 0x31, []byte{1, 4, 5, 212})
	queue := NewFrameQueue()
	if !queue.Hand(buf[:off]) {
		t.Fatal("the queue refused the first Configure-Request")
	}
	driver.SessionsIn() <- StartSession{
		LCP: testLCPConfig(), SubscriberID: "l2tp-early", Attempt: attempt,
		TunnelID: 1, SessionID: 1, Frames: ch, Dataplane: ch, HandedFrames: queue,
		LNSMode: true, MaxMRU: 1492, AuthMethod: AuthMethodNone, DisableIPv6CP: true,
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case frame := <-ch.output:
			proto, payload, _, err := ParseFrame(frame)
			if err != nil {
				t.Fatal(err)
			}
			if proto != ProtoLCP {
				continue
			}
			pkt, err := ParseLCPPacket(payload)
			if err != nil {
				t.Fatal(err)
			}
			if pkt.Code != LCPConfigureAck {
				continue
			}
			if pkt.Identifier != 0x31 {
				t.Fatalf("Configure-Ack identifier = %#x, want 0x31", pkt.Identifier)
			}
			return
		case <-deadline:
			t.Fatal("the handed Configure-Request was never answered")
		}
	}
}
