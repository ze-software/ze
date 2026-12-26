// Design: docs/architecture/ike/ipsec-10-cli-diag.md -- monitor vpn ipsec streaming handler.
// Owned by the ike component (see ai/rules/plugins.md).
// Related: show_ipsec.go -- show vpn ipsec handlers

package cmd

import (
	"context"
	"encoding/json"
	"io"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/ike/engine"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/ze"
)

const cmdMonitorVPNIPsec = "monitor vpn ipsec"

func init() {
	command.RegisterShape([]string{cmdMonitorVPNIPsec}, command.ShapeTab)
	command.RegisterColumns([]string{cmdMonitorVPNIPsec}, command.ColumnOrder{
		"timestamp", "type", "peer-name",
		fieldInitiatorSPI, fieldResponderSPI, "remote-address", "auth-method",
		"inbound-spi", "outbound-spi", "if-id",
	})
	command.RegisterAddressFields([]string{cmdMonitorVPNIPsec}, "remote-address")

	plugindispatch.RegisterStreamingHandler(cmdMonitorVPNIPsec, plugindispatch.OneShotStreamingOnly, streamIPsecMonitor)
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-ike:monitor-vpn-ipsec",
			Handler:    plugindispatch.StreamingOnlyRPC,
		},
	)
}

type ipsecMonitorEvent struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	PeerName  string `json:"peer-name"`

	InitiatorSPI string `json:"initiator-spi,omitempty"`
	ResponderSPI string `json:"responder-spi,omitempty"`
	RemoteAddr   string `json:"remote-address,omitempty"`
	AuthMethod   string `json:"auth-method,omitempty"`

	InboundSPI  uint32 `json:"inbound-spi,omitempty"`
	OutboundSPI uint32 `json:"outbound-spi,omitempty"`
	IfID        uint32 `json:"if-id,omitempty"`
}

func streamIPsecMonitor(ctx context.Context, s plugindispatch.Runtime, w io.Writer, _ string, _ command.ValidatedArgs) error {
	bus, ok := s.(ze.EventBus)
	if !ok {
		return opererr.New(
			"monitor vpn ipsec is unavailable",
			"the command runtime does not expose the daemon event bus",
			"ze show system subsystem list",
		)
	}
	ch := make(chan ipsecMonitorEvent, 64)

	unsub1 := engine.SAUp.Subscribe(bus, func(ev *engine.SAEvent) {
		select {
		case ch <- ipsecMonitorEvent{
			Type: "sa-up", Timestamp: nowUTC(), PeerName: ev.PeerName,
			InitiatorSPI: ev.InitiatorSPI, ResponderSPI: ev.ResponderSPI,
			RemoteAddr: ev.RemoteAddress, AuthMethod: ev.AuthMethod,
		}:
		default:
		}
	})
	defer unsub1()

	unsub2 := engine.SADown.Subscribe(bus, func(ev *engine.SAEvent) {
		select {
		case ch <- ipsecMonitorEvent{
			Type: "sa-down", Timestamp: nowUTC(), PeerName: ev.PeerName,
			InitiatorSPI: ev.InitiatorSPI, ResponderSPI: ev.ResponderSPI,
			RemoteAddr: ev.RemoteAddress,
		}:
		default:
		}
	})
	defer unsub2()

	unsub3 := engine.ChildUp.Subscribe(bus, func(ev *engine.ChildSAEvent) {
		select {
		case ch <- ipsecMonitorEvent{
			Type: "child-up", Timestamp: nowUTC(), PeerName: ev.PeerName,
			InboundSPI: ev.InboundSPI, OutboundSPI: ev.OutboundSPI, IfID: ev.IfID,
		}:
		default:
		}
	})
	defer unsub3()

	unsub4 := engine.ChildDown.Subscribe(bus, func(ev *engine.ChildSAEvent) {
		select {
		case ch <- ipsecMonitorEvent{
			Type: "child-down", Timestamp: nowUTC(), PeerName: ev.PeerName,
			InboundSPI: ev.InboundSPI, OutboundSPI: ev.OutboundSPI, IfID: ev.IfID,
		}:
		default:
		}
	})
	defer unsub4()

	unsub5 := engine.ChildRekey.Subscribe(bus, func(ev *engine.ChildSAEvent) {
		select {
		case ch <- ipsecMonitorEvent{
			Type: "child-rekey", Timestamp: nowUTC(), PeerName: ev.PeerName,
			InboundSPI: ev.InboundSPI, OutboundSPI: ev.OutboundSPI, IfID: ev.IfID,
		}:
		default:
		}
	})
	defer unsub5()

	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)

	for {
		select {
		case <-ctx.Done():
			return nil
		case ev := <-ch:
			if err := enc.Encode(ev); err != nil {
				return err
			}
		}
	}
}

func nowUTC() string {
	return time.Now().UTC().Format(time.RFC3339)
}
