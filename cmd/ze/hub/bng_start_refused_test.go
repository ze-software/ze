// Design: docs/architecture/core-design.md -- a service that refuses to start stays down, and ze runs with the others
// Related: bng_start_refused.go -- subsystemAvailability, clearServiceNotStarted and startRefused, the code under test
// Related: plugin_stop_order_test.go -- TestRefusedSubsystemStartIsADaemonStopToThePlugins, a subsystem that holds the boot

//go:build ze_l2tp

package hub

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/engine"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
)

// occupiedL2TPTree is an l2tp configuration whose one listener is on a loopback
// port that a socket of the test holds, and that endpoint. The kernel data
// plane is off, so that a bind that succeeds by mistake programs nothing.
func occupiedL2TPTree(t *testing.T) (*zeconfig.Tree, string) {
	t.Helper()
	const knob = "ze.l2tp.disable-kernel-dataplane"
	old := env.Get(knob)
	require.NoError(t, env.Set(knob, "true"))
	t.Cleanup(func() { require.NoError(t, env.Set(knob, old)) })

	held, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, held.Close()) })
	endpoint, ok := held.LocalAddr().(*net.UDPAddr)
	require.True(t, ok)

	tree := validL2TPTree()
	server := zeconfig.NewTree()
	server.Set("ip", "127.0.0.1")
	server.Set("port", strconv.Itoa(endpoint.Port))
	tree.GetOrCreateContainer("environment").GetOrCreateContainer("l2tp").AddListEntry("server", "main", server)
	return tree, endpoint.String()
}

// refusingIfaceBackend is an interface backend that does nothing but close.
type refusingIfaceBackend struct{ iface.Backend }

func (refusingIfaceBackend) Close() error { return nil }

// refusingBackendID keeps the name of each test backend unique: neither
// registry has a removal.
var refusingBackendID atomic.Uint64

// absentAccessPPPoEMap is a pppoe configuration whose one access interface the
// active interface backend, one of the test, cannot prepare.
func absentAccessPPPoEMap(t *testing.T) map[string]any {
	t.Helper()
	require.Empty(t, iface.ActiveBackendName(), "the test cannot replace an active interface backend")
	name := fmt.Sprintf("bng-start-refused-%d", refusingBackendID.Add(1))
	require.NoError(t, dataplane.RegisterSessionDataplane(name,
		func(context.Context, string) (dataplane.Access, error) { return nil, errors.New("no such device") }))
	require.NoError(t, iface.RegisterBackend(name,
		func() (iface.Backend, error) { return &refusingIfaceBackend{}, nil }))
	require.NoError(t, iface.LoadBackend(name))
	t.Cleanup(func() { require.NoError(t, iface.CloseBackend()) })
	return map[string]any{
		bngBlockPPPoE: map[string]any{
			"enabled":   "true",
			"interface": map[string]any{"zeabsent0": map[string]any{}},
		},
	}
}

// VALIDATES: runYANGConfig boots ze when the real L2TP or PPPoE subsystem
// refuses to start: the services built after the engine start are reached, an
// ordinary shutdown exits 0, and the service is reported once under
// doctor-service-not-started with its reason and its fix, which is one command.
// PREVENTS: ze exiting 1, with no networking, because one L2TP address does not
// bind or one PPPoE access interface is absent.
// MUTATION: registering either subsystem with RegisterSubsystem turns its case
// red.
func TestBNGStartRefusalLeavesZeRunning(t *testing.T) {
	cases := []struct {
		name    string
		config  func(t *testing.T) (l2tp *zeconfig.Tree, pppoe map[string]any, names string)
		service string
		subject string
		why     string
		fix     string
	}{
		{
			name: "l2tp listen address",
			config: func(t *testing.T) (*zeconfig.Tree, map[string]any, string) {
				tree, endpoint := occupiedL2TPTree(t)
				return tree, nil, endpoint
			},
			service: serviceNameL2TP,
			subject: subjectL2TP,
			why:     "run `delete environment l2tp server main` in the configuration and commit",
			fix:     privilege.RestartRemedy(),
		},
		{
			name: "pppoe access interface",
			config: func(t *testing.T) (*zeconfig.Tree, map[string]any, string) {
				return zeconfig.NewTree(), absentAccessPPPoEMap(t), `"zeabsent0" could not be prepared`
			},
			service: serviceNamePPPoE,
			subject: subjectPPPoE,
			why:     "no such device",
			fix:     "delete pppoe interface zeabsent0",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetAAABundleForTest(t)
			resetServicesNotStarted()
			clearAPIEnv(t)
			withCleanRegistry(t)
			stopRestartCause.Store(nil)
			rebootRequested.Store(false)
			t.Cleanup(func() {
				resetServicesNotStarted()
				plugindispatch.SetSubsystemStartRefused(tc.subject, false)
				stopRestartCause.Store(nil)
				rebootRequested.Store(false)
			})
			oldDir := env.Get("ze.config.dir")
			require.NoError(t, env.Set("ze.config.dir", t.TempDir()))
			t.Cleanup(func() { require.NoError(t, env.Set("ze.config.dir", oldDir)) })
			l2tpTree, pppoeMap, names := tc.config(t)

			// The real registration, on parameters no interface plugin of this
			// test has to apply to the host.
			oldREST, oldBNG := restBuild, bngRegister
			t.Cleanup(func() { restBuild, bngRegister = oldREST, oldBNG })
			bngRegister = func(_ *zeconfig.Tree, _ map[string]any, path string, eng *engine.Engine) ([]webPortalService, []serviceNotStarted) {
				return registerBNGSubsystems(l2tpTree, pppoeMap, path, eng)
			}

			var server *pluginserver.Server
			restBuild = func(in *apiBuildInputs, _ *apiShared) (apiServerHandle, error) {
				server = in.Server
				return apiServerHandle{
					Server:   &cleanupResultService{name: "api", calls: new([]string)},
					Shutdown: func(context.Context) error { return nil },
				}, nil
			}
			var atBuild []serviceNotStarted
			registerService("shutdown-trigger", func(*serviceDeps) (Service, error) {
				atBuild = servicesNotStartedSnapshot()
				require.NotNil(t, server)
				response, err := serverDispatcher(server, audit.REST)(t.Context(),
					plugin.CallerIdentity{Username: "admin", Authorizer: authz.StoreAuthorizer{
						Store: daemonRestartSurfacePolicy(),
					}}, "request shutdown")
				require.NoError(t, err)
				require.NotNil(t, response)
				require.Equal(t, plugin.StatusDone, response.Status)
				response.TransportComplete()
				return &cleanupResultService{name: "shutdown-trigger", calls: new([]string)}, nil
			}, nil)

			output, err := os.CreateTemp(t.TempDir(), "bng-start-refused-stderr-")
			require.NoError(t, err)
			original := os.Stderr
			os.Stderr = output
			defer func() {
				os.Stderr = original
				require.NoError(t, output.Close())
			}()
			require.NoError(t, env.Set("ze.api-server.rest.enabled", "1"))
			require.NoError(t, env.Set("ze.api-server.rest.listen", "127.0.0.1:0"))
			require.NoError(t, env.Set("ze.api-server.token", "shared-token"))

			exit := runYANGConfig(newTestStore(t), "-", []byte("environment {}\n"), nil, 0, -1,
				false, false, "", false, "", "", false, nil)

			require.Equal(t, 0, exit)
			require.Len(t, atBuild, 1)
			require.Equal(t, tc.service, atBuild[0].service)
			require.Equal(t, codeDoctorServiceNotStarted, atBuild[0].doctorCode())
			require.Contains(t, atBuild[0].problem.Why(), names)
			require.Contains(t, atBuild[0].problem.Why(), tc.why)
			require.Equal(t, tc.fix, atBuild[0].problem.Fix())
			require.True(t, plugindispatch.SubsystemStartRefused(tc.subject))
			console, err := os.ReadFile(output.Name())
			require.NoError(t, err)
			require.Contains(t, string(console), "the "+tc.service+" is not started"+keepsRunning)
		})
	}
}

// VALIDATES: the callback the engine gets records a refusal with the refusal's
// own reason, cause and fix, and drops the record of that service alone once a
// commit brings it up.
// PREVENTS: `ze doctor` hiding why the service is down, or reporting it after
// it came up.
func TestSubsystemAvailabilityReportsAndClears(t *testing.T) {
	resetServicesNotStarted()
	t.Cleanup(func() {
		resetServicesNotStarted()
		plugindispatch.SetSubsystemStartRefused(subjectPPPoE, false)
	})
	log := slog.New(slog.DiscardHandler)
	other := notStarted(serviceNameWeb, opererr.New("The web server is down.", "a test says so", "ze doctor"))
	reportServiceNotStarted(log, io.Discard, other)

	availability := subsystemAvailability(log, io.Discard, serviceNamePPPoE, subjectPPPoE, "")
	availability(opererr.Wrap(errors.New("no such device"), "Access eth9 failed", "It has no device", "delete pppoe interface eth9"))

	down := servicesNotStartedSnapshot()
	require.Len(t, down, 2)
	require.Equal(t, "Access eth9 failed: It has no device: no such device. PPPoE starts when a commit corrects this, "+
		"with no restart. If you repair the host instead, run `ze signal reload`", down[1].problem.Why())
	require.Equal(t, "delete pppoe interface eth9", down[1].problem.Fix())
	require.True(t, plugindispatch.SubsystemStartRefused(subjectPPPoE))

	// A second start forgets both together, so no command names an empty doctor.
	resetServicesNotStarted()
	require.Empty(t, servicesNotStartedSnapshot())
	require.False(t, plugindispatch.SubsystemStartRefused(subjectPPPoE))
	reportServiceNotStarted(log, io.Discard, other)
	availability(errors.New("no such device"))

	availability(nil)
	down = servicesNotStartedSnapshot()
	require.Len(t, down, 1)
	require.Equal(t, serviceNameWeb, down[0].service)
	require.False(t, plugindispatch.SubsystemStartRefused(subjectPPPoE))
}

// VALIDATES: a refusal that follows another with no nil between replaces it, so
// one finding names the later reason and its fix. The records of other services
// stay.
// PREVENTS: `ze doctor` giving the fix of a configuration that is no longer in
// force, alone or beside the right one.
// MUTATION: calling reportServiceNotStarted in subsystemAvailability turns this
// red.
func TestSubsystemAvailabilityReplacesEarlierRefusal(t *testing.T) {
	resetServicesNotStarted()
	t.Cleanup(resetServicesNotStarted)
	log := slog.New(slog.DiscardHandler)
	other := notStarted(serviceNameWeb, opererr.New("The web server is down.", "a test says so", "ze doctor"))
	reportServiceNotStarted(log, io.Discard, other)

	availability := subsystemAvailability(log, io.Discard, serviceNamePPPoE, subjectPPPoE, "")
	availability(opererr.New("Access eth8 failed", "It has no device", "delete pppoe interface eth8"))
	availability(opererr.New("Access eth9 failed", "It has no device", "delete pppoe interface eth9"))

	down := servicesNotStartedSnapshot()
	require.Len(t, down, 2)
	require.Equal(t, serviceNameWeb, down[0].service)
	require.Equal(t, serviceNamePPPoE, down[1].service)
	require.Contains(t, down[1].problem.Why(), "Access eth9 failed")
	require.Equal(t, "delete pppoe interface eth9", down[1].problem.Fix())
	require.True(t, plugindispatch.SubsystemStartRefused(subjectPPPoE))
}

// VALIDATES: the fix of a refused start is one command, true for each refusal,
// and the why names every error joined in the refusal.
// PREVENTS: `ze doctor` telling the operator to run `ze doctor`, a sentence
// where a command belongs, and a failed cleanup that no text names.
func TestStartRefusedFixIsOneCommand(t *testing.T) {
	const restart = "sudo systemctl restart ze"
	access := opererr.Wrap(errors.New("no such device"), "Access eth9 failed", "It has no device", "delete pppoe interface eth9")
	socket := opererr.Wrap(errors.New("operation not permitted"), "The socket failed", "Nothing is received.", "ze doctor")
	cases := []struct {
		name    string
		subject string
		restart string
		cause   error
		why     string
		fix     string
	}{
		{
			name:    "pppoe joined cleanup failure",
			subject: subjectPPPoE,
			cause:   errors.Join(access, errors.New("close eth8: device busy")),
			why: "Access eth9 failed: It has no device: no such device: close eth8: device busy. PPPoE starts when a commit " +
				"corrects this, with no restart. If you repair the host instead, run `ze signal reload`",
			fix: "delete pppoe interface eth9",
		},
		{
			name:    "pppoe refusal that no configuration corrects",
			subject: subjectPPPoE,
			cause:   socket,
			why: "The socket failed: Nothing is received: operation not permitted. First repair what this names. " +
				"Each reload tries to start PPPoE again, and until it starts ze refuses every commit that keeps it enabled. " +
				"To commit without PPPoE, first run `set pppoe enabled false` in the configuration",
			fix: "ze signal reload",
		},
		{
			name:    "l2tp refusal that a configuration corrects",
			subject: subjectL2TP,
			restart: restart,
			cause:   opererr.Wrap(errors.New("in use"), "No listener", "The port is held", "delete environment l2tp server main"),
			why: "When ze started: No listener: The port is held: in use. If the configuration still names this, first " +
				"repair it on the host, or run `delete environment l2tp server main` in the configuration and commit. " +
				"L2TP needs at least one listener. L2TP starts only when ze starts",
			fix: restart,
		},
		{
			name:    "l2tp plain error",
			subject: subjectL2TP,
			restart: restart,
			cause:   errors.New("no kernel worker"),
			why:     "When ze started: no kernel worker. First repair what this names. L2TP starts only when ze starts",
			fix:     restart,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			refusal := startRefused(tc.subject+" subsystem", tc.subject, tc.restart, tc.cause)
			require.Equal(t, "The "+tc.subject+" subsystem did not start.", refusal.Problem())
			require.Equal(t, tc.why, refusal.Why())
			require.Equal(t, tc.fix, refusal.Fix())
		})
	}
}
