// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- VPP FIB blackhole drop functional fixture
// Related: register_vpp_blackhole_drop.go -- registers vpp/vpp-blackhole-drop
// Related: misc_fixture_vpp.go -- shared VPP stub, peer, and ze launcher helpers

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	testpeer "github.com/ze-software/ze/internal/test/peer"
)

const (
	vppBlackholeAuthorizedPrefix   = "198.51.100.10/32"
	vppBlackholeUnauthorizedPrefix = "192.0.2.10/32"
	vppBlackholeAllowedBlock       = "198.51.100.0/24"
	vppBlackholeNextHop            = "10.0.0.1"
	vppBlackholeDummyCIDR          = "10.0.0.2/24"
	vppBlackholePathTypeDrop       = "FIB_API_PATH_TYPE_DROP"
	vppBlackholePathTypeNormal     = "FIB_API_PATH_TYPE_NORMAL"
	vppBlackholeFieldNPaths        = "n_paths"
	vppBlackholeFieldPaths         = "paths"
	vppBlackholeFieldType          = "type"
	vppBlackholeFieldNextHop       = "next_hop"
	vppBlackholeOKLine             = "OK: fib-vpp programmed 198.51.100.10/32 as FIB_API_PATH_TYPE_DROP and 192.0.2.10/32 as FIB_API_PATH_TYPE_NORMAL"
)

type vppBlackholeRouteState struct {
	isAdd    bool
	nPaths   int
	pathType string
	nextHop  string
}

// vppBlackholeDropConfig renders the daemon configuration for the AC-11 VPP
// blackhole test: vpp.external + GoVPP stub + fib { vpp {} } + dummy VPP
// interface covering next-hop 10.0.0.1 + BGP peer honoring community 65535:666
// only within 198.51.100.0/24.
func vppBlackholeDropConfig(socket string) string {
	var tb textbuf.Buffer
	tb.Str("environment {\n}\n").
		Str("bus {\n").
		Str("\tendpoint bgp-rib { internal bgp-rib; }\n").
		Str("}\n").
		Str("bgp {\n").
		Str("\tpeer peer1 {\n").
		Str("\t\tconnection {\n").
		Str("\t\t\tremote { ip ").Str(addrLoopback).Str("; }\n").
		Str("\t\t\tlocal { ip ").Str(addrLoopback).Str("; accept false; }\n").
		Str("\t\t}\n").
		Str("\t\tsession {\n").
		Str("\t\t\tasn { local 1; remote 1; }\n").
		Str("\t\t\trouter-id 1.2.3.4;\n").
		Str("\t\t\tfamily { ipv4/unicast { prefix { maximum 10000; } } }\n").
		Str("\t\t\tcapability { graceful-restart disable; }\n").
		Str("\t\t}\n").
		Str("\t\tbehavior { group-updates disable; }\n").
		Str("\t\tblackhole {\n").
		Str("\t\t\tcommunities [ \"65535:666\" ];\n").
		Str("\t\t\tprefixes [ ").Str(vppBlackholeAllowedBlock).Str(" ];\n").
		Str("\t\t}\n").
		Str("\t}\n").
		Str("}\n").
		Str("vpp {\n").
		Str("\tenabled true;\n").
		Str("\texternal true;\n").
		Str("\tapi-socket ").Str(socket).Str(";\n").
		Str("\tlcp { enabled false; }\n").
		Str("}\n").
		Str("connected {}\n").
		Str("interface {\n").
		Str("\tbackend vpp;\n").
		Str("\tdummy vpp-bh0 {\n").
		Str("\t\tunit 0 { ipv4 { address [ ").Str(vppBlackholeDummyCIDR).Str(" ]; } }\n").
		Str("\t}\n").
		Str("}\n").
		Str("fib { vpp {} }\n")
	return tb.String()
}

func vppBlackholeDropDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("vpp-blackhole-drop fixture requires the BGP port")
	}
	port, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("invalid BGP port %q: %w", args[0], err)
	}
	dir, socket, logPath, err := vppWorkPaths("vpp-blackhole-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture cleanup

	stub, err := startStrictVPPStub(ctx, socket, logPath, 40)
	if err != nil {
		return err
	}
	stubStopped := false
	defer func() {
		if !stubStopped {
			stopFixtureProcess(stub, 2*time.Second)
		}
	}()

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	peer, err := startVPPPeer(ctx, port, filepath.Join(cwd, "peer-script"), testpeer.ModeCheck)
	if err != nil {
		return err
	}
	defer stopFixtureProcess(peer, 2*time.Second)

	ze, err := startVPPZe(ctx, vppBlackholeDropConfig(socket), map[string]string{
		envConfigDir:   dir,
		envLogVPP:      logLevelInfo,
		envLogFIBVPP:   logLevelDebug,
		envLogBGP:      logLevelInfo,
		envTestBGPPort: strconv.Itoa(port),
	})
	if err != nil {
		return err
	}
	zeStopped := false
	defer func() {
		if !zeStopped {
			stopFixtureProcess(ze, 3*time.Second)
		}
	}()

	var authState, unauthState *vppBlackholeRouteState
	var scanErr error
	const pollDelay = 100 * time.Millisecond
	matched := Poll(ctx, WaitAttempts(60, pollDelay, 150), pollDelay, func() bool {
		authState, unauthState, scanErr = readVPPBlackholeRouteStates(logPath)
		if scanErr != nil {
			return true
		}
		return authState != nil && authState.isAdd && unauthState != nil && unauthState.isAdd
	})
	if scanErr != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return scanErr
	}
	if !matched {
		dumpVPPFailureEvidence(ze, logPath)
		return fmt.Errorf("stub did not log both %s and %s (auth=%+v, unauth=%+v)",
			vppBlackholeAuthorizedPrefix, vppBlackholeUnauthorizedPrefix, authState, unauthState)
	}
	if err := validateVPPBlackholeStates(*authState, *unauthState); err != nil {
		dumpVPPFailureEvidence(ze, logPath)
		return err
	}

	stopFixtureProcess(ze, 3*time.Second)
	zeStopped = true

	if err := stopStrictVPPStub(stub, logPath); err != nil {
		return err
	}
	stubStopped = true

	var ok textbuf.Buffer
	ok.Str(vppBlackholeOKLine).Byte('\n')
	return ok.StdErr()
}

func validateVPPBlackholeStates(auth, unauth vppBlackholeRouteState) error {
	if !auth.isAdd {
		return fmt.Errorf("%s: got %+v, want is_add=true", vppBlackholeAuthorizedPrefix, auth)
	}
	if auth.nPaths != 1 {
		return fmt.Errorf("%s: got %+v, want n_paths=1", vppBlackholeAuthorizedPrefix, auth)
	}
	if auth.pathType != vppBlackholePathTypeDrop {
		return fmt.Errorf("%s: got %+v, want type=%s", vppBlackholeAuthorizedPrefix, auth, vppBlackholePathTypeDrop)
	}
	if !unauth.isAdd {
		return fmt.Errorf("%s: got %+v, want is_add=true", vppBlackholeUnauthorizedPrefix, unauth)
	}
	if unauth.nPaths != 1 {
		return fmt.Errorf("%s: got %+v, want n_paths=1", vppBlackholeUnauthorizedPrefix, unauth)
	}
	if unauth.pathType != vppBlackholePathTypeNormal {
		return fmt.Errorf("%s: got %+v, want type=%s", vppBlackholeUnauthorizedPrefix, unauth, vppBlackholePathTypeNormal)
	}
	if unauth.nextHop != vppBlackholeNextHop {
		return fmt.Errorf("%s: got %+v, want next_hop=%s", vppBlackholeUnauthorizedPrefix, unauth, vppBlackholeNextHop)
	}
	return nil
}

// readVPPBlackholeRouteStates scans the stub JSONL log and returns the latest
// ip_route_add_del_v2 state for both the authorized and unauthorized prefixes.
func readVPPBlackholeRouteStates(logPath string) (*vppBlackholeRouteState, *vppBlackholeRouteState, error) {
	entries, err := plugin16ReadVPPLog(logPath)
	if err != nil {
		return nil, nil, err
	}
	var auth, unauth *vppBlackholeRouteState
	for _, entry := range entries {
		if entry.Message != vppMsgIPRouteAddDelV2 {
			continue
		}
		prefix, _ := entry.Fields[vppStubFieldPrefix].(string)
		if prefix != vppBlackholeAuthorizedPrefix {
			if prefix != vppBlackholeUnauthorizedPrefix {
				continue
			}
		}
		state, err := parseVPPBlackholeRouteState(entry)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", prefix, err)
		}
		if prefix == vppBlackholeAuthorizedPrefix {
			auth = state
		} else {
			unauth = state
		}
	}
	return auth, unauth, nil
}

func parseVPPBlackholeRouteState(entry plugin16VPPEntry) (*vppBlackholeRouteState, error) {
	isAdd, ok := vppBoolField(entry, vppStubFieldIsAdd)
	if !ok {
		return nil, errors.New("missing is_add")
	}
	state := &vppBlackholeRouteState{isAdd: isAdd}
	if !isAdd {
		return state, nil
	}
	nPaths, ok := vppNumberField(entry, vppBlackholeFieldNPaths)
	if !ok {
		return nil, errors.New("missing n_paths")
	}
	state.nPaths = nPaths
	rawPaths, ok := entry.Fields[vppBlackholeFieldPaths].([]any)
	if !ok {
		return nil, errors.New("missing paths")
	}
	if len(rawPaths) == 0 {
		return nil, errors.New("empty paths")
	}
	firstPath, ok := rawPaths[0].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("unexpected path[0] type %T", rawPaths[0])
	}
	pathType, _ := firstPath[vppBlackholeFieldType].(string)
	nextHop, _ := firstPath[vppBlackholeFieldNextHop].(string)
	state.pathType = pathType
	state.nextHop = nextHop
	return state, nil
}
