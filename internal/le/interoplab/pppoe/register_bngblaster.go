// Design: docs/labs/pppoe-interop.md -- many PPPoE lines from BNG Blaster
// Related: ../bngblaster/cycle.go -- the checks this scenario runs
// Related: scenarios.go -- prepareZeAccessConcentrator, the Ze peer reused here
package pppoe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"

	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/interoplab/bngblaster"
)

const (
	blasterScenario = "pppoe-many-lines-bngblaster"
	blasterHost     = 20
)

func init() {
	wireCheckers[blasterScenario] = checkManyLines
	scenarioPlans[blasterScenario] = manyLinesPlan
}

func manyLinesPlan(source interoplab.ScenarioSource, suffix string) (interoplab.ScenarioPlan, error) {
	if _, err := bngblaster.ReadOptions(os.LookupEnv); err != nil {
		return interoplab.ScenarioPlan{}, err
	}
	base, err := prepareZeAccessConcentrator(source, containerNames(suffix))
	if err != nil {
		return interoplab.ScenarioPlan{}, err
	}
	// Debug logs for each line would measure the log. Warnings stay.
	ze := base[0]
	ze.Arguments = interoplab.PPPDeviceArguments()
	peers := []interoplab.PeerConfig{ze, bngblaster.Peer("ze-pppoe-bngblaster-"+suffix, blasterHost)}
	plan := interoplab.ScenarioPlan{Source: source,
		Network: interoplab.NetworkSpec{Name: "ze-pppoe-" + suffix,
			// PPPoE runs on Ethernet and ze.conf names no lab address, so any
			// free subnet serves when another lab holds the usual one.
			Candidates: []interoplab.Subnet{
				{IPv4: netip.MustParsePrefix("172.30.0.0/24")},
				{IPv4: netip.MustParsePrefix("192.168.230.0/24")},
				{IPv4: netip.MustParsePrefix("192.168.231.0/24")},
			}},
		Peers: peers}
	for index := range peers {
		plan.Containers = append(plan.Containers, peers[index].Container)
	}
	return plan, nil
}

func checkManyLines(ctx context.Context, check *interoplab.CheckContext) error {
	if check == nil {
		return errors.New("the PPPoE lines checker has no check context")
	}
	if check.Lab == nil {
		return errors.New("the PPPoE lines checker has no lab")
	}
	options, err := bngblaster.ReadOptions(os.LookupEnv)
	if err != nil {
		return err
	}
	config, err := bngblaster.Config(bngblaster.AccessPPPoE, options, bngblaster.Tunnel{})
	if err != nil {
		return err
	}
	if err := waitZeRESTReady(ctx, check.Lab); err != nil {
		return err
	}
	run := bngblaster.Run{Lab: check.Lab, Access: bngblaster.AccessPPPoE, Options: options, Config: config,
		ZePeer: zeImageName, Out: os.Stdout,
		ZeSessions: func(probeCtx context.Context) (int, error) { return zeSessionCount(probeCtx, check.Lab) }}
	return run.Check(ctx)
}

// zeSessionCount reads the count and not the list, whose size grows with the
// number of lines.
func zeSessionCount(ctx context.Context, lab interoplab.CheckerLab) (int, error) {
	data, err := zeRESTData(ctx, lab, "show pppoe")
	if err != nil {
		return 0, err
	}
	var summary struct {
		Count *int `json:"session-count"`
	}
	if err := json.Unmarshal(data, &summary); err != nil {
		return 0, fmt.Errorf("decode show pppoe: %w", err)
	}
	if summary.Count == nil {
		return 0, fmt.Errorf("show pppoe answered no session-count: %.200s", data)
	}
	return *summary.Count, nil
}
