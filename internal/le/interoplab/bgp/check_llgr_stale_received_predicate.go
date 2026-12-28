// Design: docs/architecture/testing/interop.md -- what the received-LLGR_STALE scenario concludes from one answer.
// Related: check_llgr_stale_received.go -- asks FRR and Ze, and hands the answers here.
package bgp

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// frrCapabilityView is the part of FRR's `show bgp neighbor <address> json` that
// says which capabilities the session exchanged. The two graceful restart
// entries are raw, so an entry that is absent is told apart from any value.
type frrCapabilityView struct {
	State        string `json:"bgpState"`
	Capabilities *struct {
		GR            json.RawMessage `json:"gracefulRestart"`
		LLGR          json.RawMessage `json:"longLivedGracefulRestart"`
		Multiprotocol struct {
			IPv4Unicast *struct {
				Exchanged bool `json:"advertisedAndReceived"`
			} `json:"ipv4Unicast"`
		} `json:"multiprotocolExtensions"`
	} `json:"neighborCapabilities"`
}

// requireFRRWithoutGracefulRestart refuses FRR's neighbor JSON unless its
// Established session with address carried neither the Graceful Restart nor the
// Long-Lived Graceful Restart Capability in either direction. Ze's side turns
// them off too, so any entry at all is a refusal, whatever its value.
//
// The Multiprotocol Extensions entry is the control: it shows that the answer
// lists the capabilities of this session, so the two absences were measured.
func requireFRRWithoutGracefulRestart(output, address string) error {
	var neighbors map[string]*frrCapabilityView
	if err := json.Unmarshal([]byte(output), &neighbors); err != nil {
		return fmt.Errorf("decode FRR neighbor JSON: %w", err)
	}
	neighbor := neighbors[address]
	if neighbor == nil {
		return fmt.Errorf("FRR neighbor JSON holds no neighbor %s", address)
	}
	if neighbor.State != stateEstablished {
		return fmt.Errorf("FRR session with ze is %q, want %s", neighbor.State, stateEstablished)
	}
	capabilities := neighbor.Capabilities
	if capabilities == nil {
		return errors.New("FRR printed no neighborCapabilities for ze")
	}
	control := capabilities.Multiprotocol.IPv4Unicast
	if control == nil {
		return errors.New("FRR printed no ipv4Unicast multiprotocol entry, so no absence is measured")
	}
	if !control.Exchanged {
		return errors.New("FRR did not exchange ipv4Unicast with ze, so no absence is measured")
	}
	if capabilities.GR != nil {
		return fmt.Errorf("FRR reports gracefulRestart %s, want the capability on neither side", capabilities.GR)
	}
	if capabilities.LLGR != nil {
		return fmt.Errorf("FRR reports longLivedGracefulRestart %s, want the capability on neither side", capabilities.LLGR)
	}
	return nil
}

// llgrStaleRouteWant is the one path an FRR must hold for a prefix. A nil
// localPref is not judged. communities is the whole list, in any order, and an
// empty one means that the route carries no community.
type llgrStaleRouteWant struct {
	prefix, asPath string
	localPref      *uint32
	communities    []string
}

// requireLLGRStaleRoute refuses FRR's `show bgp ipv4 unicast <prefix> json`
// answer unless it holds want as its only path, valid and learned from ze.
func requireLLGRStaleRoute(output, ze string, want *llgrStaleRouteWant) error {
	var route struct {
		Prefix string `json:"prefix"`
		Paths  []struct {
			Valid     *bool   `json:"valid"`
			LocalPref *uint32 `json:"locPrf"`
			ASPath    *struct {
				String string `json:"string"`
			} `json:"aspath"`
			Community struct {
				List []string `json:"list"`
			} `json:"community"`
			Peer struct {
				ID string `json:"peerId"`
			} `json:"peer"`
		} `json:"paths"`
	}
	if err := json.Unmarshal([]byte(output), &route); err != nil {
		return fmt.Errorf("decode FRR's route %s: %w", want.prefix, err)
	}
	if len(route.Paths) == 0 {
		return fmt.Errorf("FRR holds no path for %s", want.prefix)
	}
	if route.Prefix != want.prefix {
		return fmt.Errorf("FRR answered prefix %q, want %s", route.Prefix, want.prefix)
	}
	if len(route.Paths) != 1 {
		return fmt.Errorf("FRR holds %d paths for %s, want 1", len(route.Paths), want.prefix)
	}
	path := &route.Paths[0]
	if path.Peer.ID != ze {
		return fmt.Errorf("FRR learned %s from %q, want ze at %s", want.prefix, path.Peer.ID, ze)
	}
	if path.Valid == nil {
		return fmt.Errorf("FRR prints no validity for %s", want.prefix)
	}
	if !*path.Valid {
		return fmt.Errorf("FRR holds %s as not valid", want.prefix)
	}
	if path.ASPath == nil {
		return fmt.Errorf("FRR prints no AS_PATH for %s", want.prefix)
	}
	if path.ASPath.String != want.asPath {
		return fmt.Errorf("FRR holds %s with AS_PATH %q, want %q", want.prefix, path.ASPath.String, want.asPath)
	}
	if want.localPref != nil {
		if path.LocalPref == nil {
			return fmt.Errorf("FRR prints no LOCAL_PREF for %s", want.prefix)
		}
		if *path.LocalPref != *want.localPref {
			return fmt.Errorf("FRR holds %s with LOCAL_PREF %d, want %d", want.prefix, *path.LocalPref, *want.localPref)
		}
	}
	held := slices.Sorted(slices.Values(path.Community.List))
	wanted := slices.Sorted(slices.Values(want.communities))
	if !slices.Equal(held, wanted) {
		return fmt.Errorf("FRR holds %s with communities %v, want %v", want.prefix, held, wanted)
	}
	return nil
}

// requireLLGRStaleSources refuses Ze's `show rib bgp | ... | received` answer
// unless the peers it lists for prefix are exactly sources. A source that is
// missing and a source that is one too many are both refused, so a `| limit` that
// did not narrow the rows is refused by what it let through.
func requireLLGRStaleSources(output, prefix string, sources ...string) error {
	rows, err := decodeZeBGPRoutes(output, zePipeReceived)
	if err != nil {
		return err
	}
	var held []string
	for index := range rows {
		if rows[index].Prefix != prefix {
			return fmt.Errorf("ze answered a row of %s, want %s alone", rows[index].Prefix, prefix)
		}
		held = append(held, rows[index].Attributes.Peer)
	}
	slices.Sort(held)
	wanted := slices.Sorted(slices.Values(sources))
	if !slices.Equal(held, wanted) {
		return fmt.Errorf("ze holds %s from %v, want %v", prefix, held, wanted)
	}
	return nil
}

// requireLLGRStaleWinner refuses Ze's `show rib bgp | limit prefix <prefix> |
// best` answer unless the one path the decision process ranked first came from
// source.
func requireLLGRStaleWinner(output, prefix, source string) error {
	rows, err := decodeZeBGPRoutes(output, zePipeBest)
	if err != nil {
		return err
	}
	var winners []string
	for index := range rows {
		if rows[index].Prefix != prefix {
			return fmt.Errorf("ze answered a best row of %s, want %s alone", rows[index].Prefix, prefix)
		}
		won, err := rows[index].winner()
		if err != nil {
			return err
		}
		if won {
			winners = append(winners, rows[index].Attributes.Peer)
		}
	}
	if !slices.Equal(winners, []string{source}) {
		return fmt.Errorf("ze selected %s from %v, want %s", prefix, winners, source)
	}
	return nil
}
