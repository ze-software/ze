// Design: docs/labs/l2tp-interop.md -- many L2TP lines from BNG Blaster
// Related: ../bngblaster/cycle.go -- the checks this scenario runs
// Related: scenarios.go -- the registry this adds to
package l2tp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/interoplab/bngblaster"
)

const (
	scenarioBNGBlaster = "l2tp-many-lines-bngblaster"
	// blasterHost is the container's own address, and blasterClientHost the
	// one BNG Blaster answers for itself (bngblaster.Tunnel.Client).
	blasterHost       = 20
	blasterClientHost = 21
	zeHost            = 2
)

func init() {
	registerScenario(scenarioRegistration{
		name: scenarioBNGBlaster, check: checkManyLines, failurePeers: []string{peerZe, bngblaster.PeerName},
		needsKernel: true, plan: manyLinesPlan, images: manyLinesImages,
	})
}

func manyLinesPlan(_ string, source interoplab.ScenarioSource, environment interoplab.Environment) interoplab.ScenarioPlan {
	ze := zePeer(environment.Suffix, filepath.Join(source.Directory, "ze.conf"))
	// Debug logs for each line would measure the log. Warnings stay.
	ze.Environment = nil
	peers := []interoplab.PeerConfig{ze, bngblaster.Peer("ze-l2tp-bngblaster-"+environment.Suffix, blasterHost)}
	plan := interoplab.ScenarioPlan{Source: source,
		Network: interoplab.NetworkSpec{Name: "ze-l2tp-" + environment.Suffix,
			Candidates: []interoplab.Subnet{{IPv4: netip.MustParsePrefix("172.29.0.0/24")}}},
		Prepare: func(context.Context, interoplab.PrepareContext) (interoplab.PreparedScenario, error) {
			if _, err := bngblaster.ReadOptions(os.LookupEnv); err != nil {
				return interoplab.PreparedScenario{}, err
			}
			return interoplab.PreparedScenario{Peers: peers}, nil
		}}
	for index := range peers {
		plan.Containers = append(plan.Containers, peers[index].Container)
	}
	return plan
}

func manyLinesImages(root string, _ interoplab.ScenarioSource, _ string) []interoplab.ImageBuild {
	builds, _, err := interoplab.ResolveImages(interoplab.ImageContext{Root: root}, []string{imageZe, bngblaster.ImageName})
	if err != nil {
		// These names are compile-time declarations, never external input.
		panic("BUG: the BNG Blaster scenario declares an unresolved image: " + err.Error())
	}
	return builds
}

func checkManyLines(ctx context.Context, lab labOperations, _ time.Duration) error {
	options, err := bngblaster.ReadOptions(os.LookupEnv)
	if err != nil {
		return err
	}
	// The lab has one candidate network, so its addresses are fixed.
	network := netip.MustParsePrefix("172.29.0.0/24")
	server, serverErr := addressAtHost(network, zeHost)
	client, clientErr := addressAtHost(network, blasterClientHost)
	if err := errors.Join(serverErr, clientErr); err != nil {
		return err
	}
	config, err := bngblaster.Config(bngblaster.AccessL2TP, options,
		bngblaster.Tunnel{Client: netip.PrefixFrom(client, network.Bits()), Server: server})
	if err != nil {
		return err
	}
	if _, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: time.Minute, Interval: time.Second,
		Description: "Ze REST API"},
		func(probeCtx context.Context) (int, error) { return zeSessionCount(probeCtx, lab) },
		func(int) bool { return true }); err != nil {
		return err
	}
	run := bngblaster.Run{Lab: lab, Access: bngblaster.AccessL2TP, Options: options, Config: config,
		ZePeer: peerZe, Out: os.Stdout,
		ZeSessions: func(probeCtx context.Context) (int, error) { return zeSessionCount(probeCtx, lab) }}
	return run.Check(ctx)
}

// zeSessionCount reads the count and not the list, whose size grows with the
// number of lines.
func zeSessionCount(ctx context.Context, lab labOperations) (int, error) {
	answer, err := lnsPolicyExecute(ctx, lab, "show l2tp")
	if err != nil {
		return 0, err
	}
	var summary struct {
		Count *int `json:"session-count"`
	}
	if answer.Status == "error" {
		return 0, fmt.Errorf("show l2tp: %s", answer.Error)
	}
	if err := json.Unmarshal(answer.Data, &summary); err != nil {
		return 0, fmt.Errorf("decode show l2tp: %w", err)
	}
	if summary.Count == nil {
		return 0, fmt.Errorf("show l2tp answered no session-count: %.200s", answer.raw)
	}
	return *summary.Count, nil
}
