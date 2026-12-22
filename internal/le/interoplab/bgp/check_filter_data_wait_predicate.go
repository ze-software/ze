// Design: docs/architecture/testing/interop.md -- what Ze and the daemons print while a peer waits for its IRR list.
// Related: check_filter_data_wait.go -- the checker that asks for the answers judged here.
package bgp

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const filterWaitStateReason = "filter-data-wait"

// filterWaitFRRState reads bgpState from FRR's `show bgp neighbor <ze> json`.
func filterWaitFRRState(output, ze string) (string, error) {
	var neighbors map[string]frrGRMemberNeighbor
	if err := json.Unmarshal([]byte(output), &neighbors); err != nil {
		return "", fmt.Errorf("decode FRR neighbor JSON: %w", err)
	}
	neighbor, found := neighbors[ze]
	if !found {
		return "", fmt.Errorf("FRR neighbor JSON holds no neighbor %s", ze)
	}
	if neighbor.State == "" {
		return "", errors.New("FRR printed no bgpState for its session with ze")
	}
	return neighbor.State, nil
}

// filterWaitBIRDState reads the `BGP state:` line of BIRD's
// `show protocols all <protocol>`.
func filterWaitBIRDState(output, _ string) (string, error) {
	for line := range strings.SplitSeq(output, "\n") {
		key, value, _ := strings.Cut(strings.TrimSpace(line), ":")
		if key == "BGP state" {
			return strings.TrimSpace(value), nil
		}
	}
	return "", fmt.Errorf("BIRD printed no BGP state: %s", output)
}

// filterWaitRow is the part of a `show bgp peer` row the checker reads.
type filterWaitRow struct {
	Address      string `json:"address"`
	StateReason  string `json:"state-reason"`
	ReasonDetail string `json:"reason-detail"`
	// EORReceived counts over the peer's life, not over one session. A row
	// without it is refused, never read as zero.
	EORReceived *uint32 `json:"eor-received"`
}

// filterWaitEORCount reads how many End-of-RIB markers Ze counted from peer
// address since the peer started.
func filterWaitEORCount(output, address string) (uint32, error) {
	row, err := filterWaitZeRow(output, address)
	if err != nil {
		return 0, err
	}
	if row.EORReceived == nil {
		return 0, fmt.Errorf("ze's row of %s holds no eor-received", address)
	}
	return *row.EORReceived, nil
}

func filterWaitZeRow(output, address string) (filterWaitRow, error) {
	rows, err := decodeZePeerRows[filterWaitRow](output)
	if err != nil {
		return filterWaitRow{}, err
	}
	for _, row := range rows {
		if row.Address == address {
			return row, nil
		}
	}
	return filterWaitRow{}, fmt.Errorf("ze shows no peer %s", address)
}

// requireFilterWaitReason requires that Ze's row of peer address names the
// wait, and that its detail holds each of details.
func requireFilterWaitReason(output, address string, details ...string) error {
	row, err := filterWaitZeRow(output, address)
	if err != nil {
		return err
	}
	if row.StateReason != filterWaitStateReason {
		return fmt.Errorf("the state-reason of %s is %q, want %s", address, row.StateReason, filterWaitStateReason)
	}
	for _, detail := range details {
		if !strings.Contains(row.ReasonDetail, detail) {
			return fmt.Errorf("the reason-detail of %s is %q, want it to hold %q", address, row.ReasonDetail, detail)
		}
	}
	return nil
}

// judgeFilterWaitTable answers err while Ze does not hold inside from peer yet,
// and refused when it holds outside, which no later answer can repair.
func judgeFilterWaitTable(output, peer, inside, outside string) (refused, err error) {
	routes, err := decodeZeBGPRoutes(output, zePipeReceived)
	if err != nil {
		return nil, err
	}
	accepted := false
	for index := range routes {
		if routes[index].Attributes.Peer != peer {
			continue
		}
		switch routes[index].Prefix {
		case inside:
			accepted = true
		case outside:
			refused = fmt.Errorf("ze accepted %s from %s, which its IRR list does not hold", outside, peer)
		}
	}
	if !accepted {
		return refused, fmt.Errorf("ze does not hold %s from %s", inside, peer)
	}
	return refused, nil
}
