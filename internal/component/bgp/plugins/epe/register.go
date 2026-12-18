// Design: docs/architecture/wire/nlri-bgpls.md -- native EPE plugin registration

package epe

import (
	"fmt"
	"log/slog"

	epeyang "github.com/ze-software/ze/internal/component/bgp/plugins/epe/yang"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/linkstateevents"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var epeLogger = slog.Default()

func epeBusSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: Name + ":" + linkstateevents.EventType},
		{Message: mplsfib.Namespace + ":" + mplsfib.EventEntry},
	}
}

func epeBusReceives() []rpc.MessageReceiveDecl {
	return []rpc.MessageReceiveDecl{
		{Message: bgpevents.Namespace + ":" + bgpevents.EventState},
	}
}

func init() {
	reg := registry.Registration{Name: Name, Description: "Native BGP Egress Peer Engineering segments",
		RFCs: []string{"9086"}, Features: "yang", YANG: epeyang.ZeBGPEpeConf, ConfigRoots: []string{configRoot},
		// A SID is advertised only once the FIB owner acknowledges its label, and
		// that acknowledgement is a Go callback on the daemon's event bus
		// (mplsfib.EntryBatch.Acknowledge), which no forked process can receive.
		RunsInProcessOnly: true,
		NeedsDataPlane:    true, Sends: epeBusSends(), Receives: epeBusReceives(), RunEngine: runEPEProducer,
		ConfigureEngineLogger:   func(name string) { epeLogger = slogutil.Logger(name) },
		InProcessConfigVerifier: func(sections []rpc.ConfigSection) error { _, err := ParseConfig(sections); return err }}
	if err := registry.Register(reg); err != nil {
		panic(fmt.Sprintf("BUG: register BGP EPE producer: %v", err))
	}
}
