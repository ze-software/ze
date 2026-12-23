// Design: docs/architecture/forked-route-install.md -- a plugin that names a route's table on the wire
// Related: route_table_fixture.go -- the route-table scenarios this plugin runs
// Related: vpp_fixture_route_table.go -- the same against the VPP stub
// Related: raw_no_inspect_fixture.go -- the other plugin written against the documented wire
//
// A route entry's table is one field of its JSON. This plugin speaks the wire
// itself, so a scenario can send an entry that names a table, one that names an
// invalid table and one that names none, whatever the SDK's entry type carries.

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// rawCallbackPostStartup is the callback the daemon sends once every plugin is
// ready, the first point at which a plugin may dispatch a command.
const rawCallbackPostStartup = rawCallbackPrefix + "post-startup"

// tableRoute is one route-install or route-remove entry as it is written on
// the wire. A zero TableID leaves the key out: the entry names no table.
type tableRoute struct {
	Protocol       string `json:"protocol"`
	AFI            uint16 `json:"afi"`
	SAFI           uint8  `json:"safi"`
	Prefix         string `json:"prefix"`
	TableID        uint32 `json:"table-id,omitempty"`
	NextHop        string `json:"next-hop,omitempty"`
	NextHopTableID uint32 `json:"next-hop-table-id,omitempty"`
	Interface      string `json:"interface,omitempty"`
	SRv6SID        string `json:"srv6-sid,omitempty"`
}

// tableRouteBatch is the input both route operations take.
type tableRouteBatch struct {
	Routes []tableRoute `json:"routes"`
}

// routeTablePlugin is a connected plugin that finished its startup. Only
// runRouteTablePlugin makes one. Safe for concurrent use.
type routeTablePlugin struct {
	mux *rpc.MuxConn
}

// install sends one route-install batch and requires the daemon to apply every
// entry of it.
func (p routeTablePlugin) install(ctx context.Context, routes ...tableRoute) error {
	raw, err := p.mux.CallRPC(ctx, rpc.MethodRouteInstall, &tableRouteBatch{Routes: routes})
	if err != nil {
		return fmt.Errorf("route-install: %w", err)
	}
	var output rpc.RouteInstallOutput
	if err := json.Unmarshal(raw, &output); err != nil {
		return fmt.Errorf("decode the route-install answer %s: %w", raw, err)
	}
	if int(output.Installed) != len(routes) {
		return fmt.Errorf("route-install applied %d of %d entries", output.Installed, len(routes))
	}
	return nil
}

// remove withdraws the routes given and requires the daemon to apply every
// entry. A route-remove entry holds a route's identity alone, so the forwarding
// fields are left out.
func (p routeTablePlugin) remove(ctx context.Context, routes ...tableRoute) error {
	identities := make([]tableRoute, 0, len(routes))
	for _, route := range routes {
		identities = append(identities, tableRoute{
			Protocol: route.Protocol, AFI: route.AFI, SAFI: route.SAFI,
			Prefix: route.Prefix, TableID: route.TableID,
		})
	}
	raw, err := p.mux.CallRPC(ctx, rpc.MethodRouteRemove, &tableRouteBatch{Routes: identities})
	if err != nil {
		return fmt.Errorf("route-remove: %w", err)
	}
	var output rpc.RouteRemoveOutput
	if err := json.Unmarshal(raw, &output); err != nil {
		return fmt.Errorf("decode the route-remove answer %s: %w", raw, err)
	}
	if int(output.Removed) != len(routes) {
		return fmt.Errorf("route-remove applied %d of %d entries", output.Removed, len(routes))
	}
	return nil
}

// command runs one operator command and answers its data. A refused command is
// an error that holds the refusal's text.
func (p routeTablePlugin) command(ctx context.Context, line string) (json.RawMessage, error) {
	// The daemon answers a command as a head, records and a terminator, never as
	// one result line.
	answer, err := p.mux.CallAnswer(ctx, rpc.MethodDispatchCommand, &rpc.DispatchCommandInput{Command: line})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", line, err)
	}
	// CollapseAnswer reads the records to their end, which fills the rest.
	data, collapseErr := rpc.CollapseAnswer(answer)
	if err := answer.Err(); err != nil {
		return nil, fmt.Errorf("read the answer of %s: %w", line, err)
	}
	if collapseErr != nil {
		return nil, fmt.Errorf("decode the answer of %s: %w", line, collapseErr)
	}
	if err := answer.Failure(); err != nil {
		return nil, fmt.Errorf("%s: %w", line, err)
	}
	if verdict := answer.Verdict(); verdict != statusDone {
		return nil, fmt.Errorf("%s: status %s: %s", line, verdict, data)
	}
	return data, nil
}

// start runs the startup stages and returns once every plugin is ready.
func (p routeTablePlugin) start(ctx context.Context, registration *sdk.Registration) error {
	stages := []struct {
		method   string
		input    any
		callback string
	}{
		{rpc.MethodDeclareRegistration, registration, rawCallbackConfigure},
		{rawMethodCapabilities, struct{}{}, rawCallbackShareRegistry},
		{rawMethodReady, struct{}{}, rawCallbackPostStartup},
	}
	for _, stage := range stages {
		if _, err := p.mux.CallRPC(ctx, stage.method, stage.input); err != nil {
			return fmt.Errorf("%s: %w", stage.method, err)
		}
		if err := p.serveUntil(ctx, stage.callback); err != nil {
			return fmt.Errorf("wait for %s: %w", stage.callback, err)
		}
	}
	return nil
}

// serveUntil answers the daemon's callbacks and returns once it acknowledged
// last. Every other callback is refused as unknown.
func (p routeTablePlugin) serveUntil(ctx context.Context, last string) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case request, open := <-p.mux.Requests():
			if !open {
				return errors.New("the daemon closed the connection")
			}
			if request.Method == last {
				return p.mux.SendOK(ctx, request.ID)
			}
			var refusal textbuf.Buffer
			refusal.Str("unknown method: ").Str(request.Method)
			if err := p.mux.SendError(ctx, request.ID, refusal.String()); err != nil {
				return fmt.Errorf("refuse %s: %w", request.Method, err)
			}
		}
	}
}

// serveCallbacks is the one worker that answers callbacks while a scenario
// runs. It closes served when it ends: at the daemon's bye, when the connection
// closes, or when ctx is canceled.
func (p routeTablePlugin) serveCallbacks(ctx context.Context, served chan<- struct{}) {
	defer close(served)
	// Its error says how the connection ended. A connection lost too early
	// fails the scenario's own calls, which report it.
	_ = p.serveUntil(ctx, rawCallbackBye) //nolint:errcheck // reported by the scenario's own calls
}

// runRouteTablePlugin connects as the plugin the daemon started, or as
// routeTablePlugName when the daemon gave no name, runs scenario
// once every plugin is ready, and then asks the daemon to stop.
func runRouteTablePlugin(ctx context.Context, scenario func(context.Context, routeTablePlugin) error) error {
	registration := mergeObserverSends(&sdk.Registration{ProtocolVersion: rpc.ProtocolVersion})
	if declared, err := answerQuery(registration); declared {
		return err
	}
	name := env.Get("ze.plugin.name")
	if name == "" {
		name = routeTablePlugName
	}
	conn, err := sdk.DialTLSEnvRaw(name)
	if err != nil {
		return fmt.Errorf("connect %s: %w", name, err)
	}
	plugin := routeTablePlugin{mux: rpc.NewMuxConn(rpc.NewConn(conn, conn))}
	defer plugin.mux.Close() //nolint:errcheck // the scenario result carries the useful error
	if err := plugin.start(ctx, registration); err != nil {
		return err
	}

	serveCtx, stopServing := context.WithCancel(ctx)
	defer stopServing()
	served := make(chan struct{})
	go plugin.serveCallbacks(serveCtx, served)

	scenarioErr := scenario(ctx, plugin)
	// Reported before the shutdown: the runner reads this line from the daemon,
	// which relays a plugin's stderr only while both run.
	ReportFailure(scenarioErr)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = plugin.command(shutdownCtx, "request shutdown") //nolint:errcheck // the daemon can close the connection before it answers
	select {
	case <-served:
	case <-shutdownCtx.Done():
		stopServing()
		<-served
	}
	return scenarioErr
}
