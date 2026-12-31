// Design: docs/research/vpp-deployment-reference.md -- enable VPP linux-cp OSI passthrough for IS-IS/ES-IS
// Related: lcp_osi.go -- EnableLCPOSIProtocols under test

package vpp

import (
	"errors"
	"strings"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/lcp"

	"github.com/ze-software/ze/internal/core/opererr"
)

type lcpOSITestChannel struct {
	api.Channel
	compatErr error
	sent      []uint8
	replyErr  error
	retval    int32
}

type lcpOSITestReqCtx struct {
	retErr  error
	retval  int32
	onReply func()
}

func (c *lcpOSITestChannel) SetReplyTimeout(time.Duration) {}
func (c *lcpOSITestChannel) Close()                        {}
func (c *lcpOSITestChannel) CheckCompatiblity(...api.Message) error {
	return c.compatErr
}
func (c *lcpOSITestChannel) SendRequest(msg api.Message) api.RequestCtx {
	if req, ok := msg.(*lcp.LcpOsiProtoEnable); ok {
		c.sent = append(c.sent, req.OsiProto)
	}
	return &lcpOSITestReqCtx{retErr: c.replyErr, retval: c.retval}
}

func (r *lcpOSITestReqCtx) ReceiveReply(msg api.Message) error {
	if r.onReply != nil {
		r.onReply()
	}
	if r.retErr != nil {
		return r.retErr
	}
	if rep, ok := msg.(*lcp.LcpOsiProtoEnableReply); ok {
		rep.Retval = r.retval
	}
	return nil
}

func newLCPOSITestConnector(ch api.Channel, generation uint64) *Connector {
	c := NewConnector("/test/api.sock")
	c.conn = &recordingConnection{channel: ch}
	c.connected = true
	c.generation = generation
	return c
}

// VALIDATES: EnableLCPOSIProtocols registers both IS-IS (0x83) and ES-IS (0x82)
// with VPP linux-cp on the connected generation, skips stubs cleanly on
// CompatibilityError, refuses generation swaps, and surfaces non-zero retvals.
func TestEnableLCPOSIProtocols(t *testing.T) {
	t.Run("registers ISIS and ESIS", func(t *testing.T) {
		ch := &lcpOSITestChannel{}
		conn := newLCPOSITestConnector(ch, 7)
		if err := EnableLCPOSIProtocols(t.Context(), conn, 7); err != nil {
			t.Fatalf("EnableLCPOSIProtocols: %v", err)
		}
		if len(ch.sent) != 2 || ch.sent[0] != 0x83 || ch.sent[1] != 0x82 {
			t.Fatalf("sent protos = %v, want [0x83 0x82]", ch.sent)
		}
	})

	t.Run("skips cleanly on CompatibilityError", func(t *testing.T) {
		ch := &lcpOSITestChannel{compatErr: &api.CompatibilityError{IncompatibleMessages: []string{"lcp_osi_proto_enable"}}}
		conn := newLCPOSITestConnector(ch, 7)
		if err := EnableLCPOSIProtocols(t.Context(), conn, 7); err != nil {
			t.Fatalf("EnableLCPOSIProtocols on stub: %v", err)
		}
		if len(ch.sent) != 0 {
			t.Fatalf("sent %v despite CompatibilityError", ch.sent)
		}
	})

	t.Run("names osi_plugin.so on non-zero Retval", func(t *testing.T) {
		ch := &lcpOSITestChannel{retval: -30}
		conn := newLCPOSITestConnector(ch, 7)
		err := EnableLCPOSIProtocols(t.Context(), conn, 7)
		if err == nil {
			t.Fatal("expected refusal on non-zero retval")
		}
		oe, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("error = %T (%v), want *opererr.Error", err, err)
		}
		if !strings.Contains(oe.Why(), "osi_plugin.so") {
			t.Fatalf("Why() = %q, want it to name osi_plugin.so", oe.Why())
		}
	})

	t.Run("refuses mismatched generation", func(t *testing.T) {
		ch := &lcpOSITestChannel{}
		conn := newLCPOSITestConnector(ch, 8)
		err := EnableLCPOSIProtocols(t.Context(), conn, 7)
		if !errors.Is(err, errVppGenerationChanged) {
			t.Fatalf("error = %v, want errVppGenerationChanged", err)
		}
		if len(ch.sent) != 0 {
			t.Fatalf("sent %v despite generation mismatch", ch.sent)
		}
	})
}
