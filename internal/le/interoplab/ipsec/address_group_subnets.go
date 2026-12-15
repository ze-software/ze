// Design: docs/architecture/testing/interop.md -- address-group traffic-selector interop in responder and initiator roles.
// Related: checkers.go -- scenarioCheckers registers responder-address-group-subnets and initiator-address-group-subnets.
// Related: helpers.go -- ESP policy pair, directed SA counter, ping, and Ze CLI queries.
// Related: spddiscard.go -- requireESPStill and xfrmStatInPolBlock reused for off-policy verification.
// RFC: standards/rfc/short/rfc7296.md -- Traffic Selector payloads and narrowing (Sections 2.9 and 3.13).

package ipsec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	responderAddressGroupScenario = "responder-address-group-subnets"
	initiatorAddressGroupScenario = "initiator-address-group-subnets"

	// addressGroupSitePrefix and the two branch prefixes match the @sites and
	// @branches policy address-groups in both scenarios' ze.conf.
	addressGroupSitePrefix    = "10.2.0.0/24"
	addressGroupBranch1Prefix = "10.1.0.0/24"
	addressGroupBranch2Prefix = "10.3.0.0/24"

	// Inner host addresses inside the negotiated selector prefixes and one
	// off-policy address outside every selector.
	addressGroupSiteInner      = "10.2.0.5"
	addressGroupBranch1Inner   = "10.1.0.5"
	addressGroupBranch2Inner   = "10.3.0.5"
	addressGroupOffPolicyInner = "10.4.0.5"

	addressGroupSwanChild      = "ze-child"
	addressGroupOffPolicyCount = 3

	policyActionProtect = "protect"
	selectorFieldLocal  = "local"
	selectorFieldRemote = "remote"
)

// zeDataplanePolicy is one row of `show vpn ipsec dataplane policy | json`,
// carrying the fields needed to verify Ze's installed Child SA protect policies.
type zeDataplanePolicy struct {
	Direction  string `json:"direction"`
	Action     string `json:"action"`
	Source     string `json:"src"`
	Target     string `json:"dst"`
	Owner      string `json:"owner"`
	OwnerKnown bool   `json:"owner-known"`
}

// checkResponderAddressGroupSubnets proves AC-9 of
// spec-address-group-consumers-3-services-protocols against strongSwan 6.1.0:
// Ze, as responder with `traffic-selector 1 { local prefix @sites; remote prefix
// @branches; }`, expands both address groups and accepts strongSwan's proposal
// of 10.1.0.0/24 and 10.3.0.0/24 toward 10.2.0.0/24 on one Child SA, carries
// bidirectional traffic over both branches with advancing directional SA
// counters, and keeps off-policy traffic off the SA.
func checkResponderAddressGroupSubnets(ctx context.Context, lab *scenarioLab) error {
	return checkAddressGroupSubnets(ctx, lab, responderAddressGroupScenario, false)
}

// checkInitiatorAddressGroupSubnets proves AC-10 of
// spec-address-group-consumers-3-services-protocols against strongSwan 6.1.0:
// Ze, as initiator with `traffic-selector 1 { local prefix @sites; remote prefix
// @branches; }`, proposes TSi 10.2.0.0/24 and TSr {10.1.0.0/24, 10.3.0.0/24},
// strongSwan accepts both pairs on one Child SA, bidirectional traffic crosses
// both branches with advancing directional SA counters, and off-policy traffic
// leaves SA counters unchanged.
func checkInitiatorAddressGroupSubnets(ctx context.Context, lab *scenarioLab) error {
	return checkAddressGroupSubnets(ctx, lab, initiatorAddressGroupScenario, true)
}

func checkAddressGroupSubnets(ctx context.Context, lab *scenarioLab, scenario string, wantInitiator bool) error {
	fail := func(assertion int, cause error) error {
		var tb textbuf.Buffer
		tb.Str("scenario ").Str(scenario).Str(" assertion ").Str(strconv.Itoa(assertion)).Str(": ").Err(cause)
		return errors.New(tb.String())
	}

	// Assertion 1: IKE SA, Child SA, and ESP states established on both peers.
	if err := lab.waitSA(ctx, lab.timeout); err != nil {
		return fail(1, err)
	}
	if err := lab.waitChild(ctx, addressGroupSwanChild); err != nil {
		return fail(1, err)
	}
	for _, peer := range []string{zePeer, swanPeer} {
		if _, err := lab.waitXFRM(ctx, peer); err != nil {
			return fail(1, err)
		}
	}

	// Assertion 2: BOTH negotiated selector pairs on BOTH peers (kernel + daemon views),
	// and Ze reports the expected initiator/responder role.
	wantPairs := map[string]struct{}{
		policyPair(addressGroupBranch1Prefix, addressGroupSitePrefix): {},
		policyPair(addressGroupBranch2Prefix, addressGroupSitePrefix): {},
	}
	for _, peer := range []string{swanPeer, zePeer} {
		_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
			Timeout:     lab.timeout,
			Interval:    2 * time.Second,
			Description: peer + " ESP policies for both address-group selector pairs",
		}, func(probe context.Context) (map[string]struct{}, error) {
			return lab.espPolicyPairs(probe, peer)
		}, func(pairs map[string]struct{}) bool {
			return maps.Equal(pairs, wantPairs)
		})
		if err != nil {
			return fail(2, err)
		}
	}
	if err := lab.requireZeIKERole(ctx, wantInitiator); err != nil {
		return fail(2, err)
	}
	listing, err := lab.listSAs(ctx)
	if err != nil {
		return fail(2, err)
	}
	wantSwanLocal := map[string]struct{}{
		addressGroupBranch1Prefix: {},
		addressGroupBranch2Prefix: {},
	}
	wantSwanRemote := map[string]struct{}{
		addressGroupSitePrefix: {},
	}
	if err := requireSwanChildSelectors(listing, addressGroupSwanChild, wantSwanLocal, wantSwanRemote); err != nil {
		return fail(2, err)
	}
	policies, answer, err := lab.dataplanePolicies(ctx)
	if err != nil {
		return fail(2, err)
	}
	wantZeOut := map[string]struct{}{
		directedPolicyPair(addressGroupSitePrefix, addressGroupBranch1Prefix): {},
		directedPolicyPair(addressGroupSitePrefix, addressGroupBranch2Prefix): {},
	}
	wantZeIn := map[string]struct{}{
		directedPolicyPair(addressGroupBranch1Prefix, addressGroupSitePrefix): {},
		directedPolicyPair(addressGroupBranch2Prefix, addressGroupSitePrefix): {},
	}
	if err := requireZeDataplaneProtectPairs(policies, swanConfigPeer, wantZeOut, wantZeIn); err != nil {
		return fail(2, fmt.Errorf("%w; answer: %s", err, answer))
	}

	// Assertion 3: install inner host addresses and routes for both branches and off-policy probes.
	if err := lab.addressGroupInnerRoutes(ctx); err != nil {
		return fail(3, err)
	}

	// Assertion 4: probe traffic across BOTH branches in BOTH directions, requiring all
	// four directional SA counters (zeEncrypts, swanDecrypts, swanEncrypts, zeDecrypts)
	// to advance for each probe.
	branchProbes := []struct {
		label string
		probe pingProbe
	}{
		{
			label: "branch 1 (Ze " + addressGroupSiteInner + " -> strongSwan " + addressGroupBranch1Inner + ")",
			probe: pingProbe{peer: zePeer, source: addressGroupSiteInner, target: addressGroupBranch1Inner},
		},
		{
			label: "branch 1 (strongSwan " + addressGroupBranch1Inner + " -> Ze " + addressGroupSiteInner + ")",
			probe: pingProbe{peer: swanPeer, source: addressGroupBranch1Inner, target: addressGroupSiteInner},
		},
		{
			label: "branch 2 (Ze " + addressGroupSiteInner + " -> strongSwan " + addressGroupBranch2Inner + ")",
			probe: pingProbe{peer: zePeer, source: addressGroupSiteInner, target: addressGroupBranch2Inner},
		},
		{
			label: "branch 2 (strongSwan " + addressGroupBranch2Inner + " -> Ze " + addressGroupSiteInner + ")",
			probe: pingProbe{peer: swanPeer, source: addressGroupBranch2Inner, target: addressGroupSiteInner},
		},
	}
	for _, step := range branchProbes {
		msg := step.label + " did not cross the address-group Child SA"
		if err := lab.verifyESPDirectionsToward(ctx, msg, step.probe, espBothDirections); err != nil {
			return fail(4, err)
		}
	}

	// Assertion 5: off-policy probes in BOTH directions MUST NOT traverse the SA
	// (every directional SA counter stays unchanged and Ze's SPD drops the packets).
	offPolicyProbes := []struct {
		label string
		probe pingProbe
		block string
	}{
		{
			label: "off-policy (Ze " + addressGroupSiteInner + " -> " + addressGroupOffPolicyInner + ")",
			probe: pingProbe{peer: zePeer, source: addressGroupSiteInner, target: addressGroupOffPolicyInner},
			block: xfrmStatOutPolBlock,
		},
		{
			label: "off-policy (strongSwan " + addressGroupOffPolicyInner + " -> Ze " + addressGroupSiteInner + ")",
			probe: pingProbe{peer: swanPeer, source: addressGroupOffPolicyInner, target: addressGroupSiteInner},
			block: xfrmStatInPolBlock,
		},
	}
	for _, step := range offPolicyProbes {
		if err := lab.requireOffPolicyUntouched(ctx, step.probe, step.block); err != nil {
			return fail(5, fmt.Errorf("%s: %w", step.label, err))
		}
	}

	return nil
}

// addressGroupInnerRoutes installs the inner site, branch, and off-policy loopback
// addresses and routes on both peers. Every route names the peer's lab gateway on
// eth0 so both tunneled traffic and off-policy probes reach the kernel XFRM lookup.
func (l *scenarioLab) addressGroupInnerRoutes(ctx context.Context) error {
	steps := []struct {
		peer    string
		command []string
	}{
		{zePeer, []string{"ip", ipObjectAddress, ipWordReplace, addressGroupSiteInner + "/32", ipArgDev, "lo"}},
		{zePeer, []string{"ip", ipWordRoute, ipWordReplace, addressGroupBranch1Inner + "/32", ipWordVia, swanIP, ipArgDev, containerInterface, ipWordSrc, addressGroupSiteInner}},
		{zePeer, []string{"ip", ipWordRoute, ipWordReplace, addressGroupBranch2Inner + "/32", ipWordVia, swanIP, ipArgDev, containerInterface, ipWordSrc, addressGroupSiteInner}},
		{zePeer, []string{"ip", ipWordRoute, ipWordReplace, addressGroupOffPolicyInner + "/32", ipWordVia, swanIP, ipArgDev, containerInterface, ipWordSrc, addressGroupSiteInner}},
		{swanPeer, []string{"ip", ipObjectAddress, ipWordReplace, addressGroupBranch1Inner + "/32", ipArgDev, "lo"}},
		{swanPeer, []string{"ip", ipObjectAddress, ipWordReplace, addressGroupBranch2Inner + "/32", ipArgDev, "lo"}},
		{swanPeer, []string{"ip", ipObjectAddress, ipWordReplace, addressGroupOffPolicyInner + "/32", ipArgDev, "lo"}},
		{swanPeer, []string{"ip", ipWordRoute, ipWordReplace, addressGroupSiteInner + "/32", ipWordVia, zeIP, ipArgDev, containerInterface}},
	}
	for _, step := range steps {
		if _, err := l.exec(ctx, step.peer, step.command...); err != nil {
			return fmt.Errorf("%s: %s: %w", step.peer, strings.Join(step.command, " "), err)
		}
	}
	return nil
}

// requireZeIKERole refuses unless `show vpn ipsec | json` lists an established
// IKE SA for swanConfigPeer with the expected initiator/responder role.
func (l *scenarioLab) requireZeIKERole(ctx context.Context, wantInitiator bool) error {
	records, answer, err := l.zeIKESAs(ctx)
	if err != nil {
		return err
	}
	return checkZeIKERole(records, swanConfigPeer, wantInitiator, answer)
}

func checkZeIKERole(records []map[string]any, peer string, wantInitiator bool, answer string) error {
	for _, record := range records {
		if record["peer-name"] != peer {
			continue
		}
		if record["state"] != zeStateEstablished {
			continue
		}
		isInit, ok := record["is-initiator"].(bool)
		if !ok {
			return fmt.Errorf("ze IKE SA for %s carries no boolean is-initiator; answer: %s", peer, answer)
		}
		if isInit != wantInitiator {
			return fmt.Errorf("ze IKE SA for %s reports is-initiator=%t, want %t; answer: %s", peer, isInit, wantInitiator, answer)
		}
		return nil
	}
	return fmt.Errorf("ze lists no established IKE SA for %s; answer: %s", peer, answer)
}

// dataplanePolicies reads Ze's installed SPD entries from `show vpn ipsec dataplane policy | json`.
func (l *scenarioLab) dataplanePolicies(ctx context.Context) ([]zeDataplanePolicy, string, error) {
	answer, err := l.zeCLI(ctx, "show vpn ipsec dataplane policy | json")
	if err != nil {
		return nil, answer, err
	}
	records, err := decodeZeDataplanePolicies(answer)
	return records, answer, err
}

func decodeZeDataplanePolicies(answer string) ([]zeDataplanePolicy, error) {
	var records []zeDataplanePolicy
	if err := json.Unmarshal([]byte(strings.TrimSpace(answer)), &records); err != nil {
		return nil, fmt.Errorf("show vpn ipsec dataplane policy | json is not a list of policies: %w; answer: %s", err, answer)
	}
	return records, nil
}

func directedPolicyPair(src, dst string) string {
	var tb textbuf.Buffer
	return tb.Str(src).Str("->").Str(dst).String()
}

// requireZeDataplaneProtectPairs verifies that Ze's own `show vpn ipsec dataplane policy`
// output holds the exact expected outbound and inbound protect selector pairs for owner.
func requireZeDataplaneProtectPairs(policies []zeDataplanePolicy, owner string, wantOut, wantIn map[string]struct{}) error {
	gotOut := make(map[string]struct{})
	gotIn := make(map[string]struct{})
	for i := range policies {
		p := policies[i]
		if !p.OwnerKnown {
			continue
		}
		if p.Owner != owner {
			continue
		}
		if p.Action != policyActionProtect {
			continue
		}
		pair := directedPolicyPair(p.Source, p.Target)
		switch p.Direction {
		case xfrmDirOut:
			gotOut[pair] = struct{}{}
		case xfrmDirIn:
			gotIn[pair] = struct{}{}
		}
	}
	if !maps.Equal(gotOut, wantOut) {
		return fmt.Errorf("ze outbound protect policies for %s = %v, want %v", owner, sortedKeys(gotOut), sortedKeys(wantOut))
	}
	if !maps.Equal(gotIn, wantIn) {
		return fmt.Errorf("ze inbound protect policies for %s = %v, want %v", owner, sortedKeys(gotIn), sortedKeys(wantIn))
	}
	return nil
}

// requireSwanChildSelectors parses strongSwan's `swanctl --list-sas` output for the
// named installed Child SA and requires its negotiated local and remote selector sets
// to match wantLocal and wantRemote exactly. Handles both space-separated single-line
// and repeated multi-line `local`/`remote` formats emitted by list_sas.c.
func requireSwanChildSelectors(listing, child string, wantLocal, wantRemote map[string]struct{}) error {
	prefix := child + ":"
	gotLocal := make(map[string]struct{})
	gotRemote := make(map[string]struct{})
	foundChild := false
	childIndent := -1

	for line := range strings.SplitSeq(listing, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		trimmed := strings.TrimSpace(line)

		if !foundChild {
			if strings.HasPrefix(trimmed, prefix) && strings.Contains(trimmed, "INSTALLED") {
				foundChild = true
				childIndent = indent
			}
			continue
		}
		if indent <= childIndent {
			break
		}
		fields := strings.Fields(trimmed)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case selectorFieldLocal:
			for _, token := range fields[1:] {
				gotLocal[token] = struct{}{}
			}
		case selectorFieldRemote:
			for _, token := range fields[1:] {
				gotRemote[token] = struct{}{}
			}
		}
	}
	if !foundChild {
		return fmt.Errorf("strongSwan lists no INSTALLED Child SA %q:\n%s", child, interoplab.OutputExcerpt(listing))
	}
	if !maps.Equal(gotLocal, wantLocal) {
		return fmt.Errorf("strongSwan Child SA %q local selectors = %v, want %v:\n%s",
			child, sortedKeys(gotLocal), sortedKeys(wantLocal), interoplab.OutputExcerpt(listing))
	}
	if !maps.Equal(gotRemote, wantRemote) {
		return fmt.Errorf("strongSwan Child SA %q remote selectors = %v, want %v:\n%s",
			child, sortedKeys(gotRemote), sortedKeys(wantRemote), interoplab.OutputExcerpt(listing))
	}
	return nil
}

// requireOffPolicyUntouched sends addressGroupOffPolicyCount echoes along probe and
// requires 100% packet loss, Ze's XFRM block counter to rise by at least the count
// sent, and every directional SA counter in espBothDirections to stay unchanged.
func (l *scenarioLab) requireOffPolicyUntouched(ctx context.Context, probe pingProbe, block string) error {
	blockedBefore, err := l.xfrmStat(ctx, block)
	if err != nil {
		return err
	}
	before, err := l.espCounters(ctx, espBothDirections)
	if err != nil {
		return err
	}
	output := l.execQuiet(ctx, probe.peer, pingCommand(probe, addressGroupOffPolicyCount)...)
	loss, err := pingLoss(output)
	if err != nil {
		return fmt.Errorf("ping from %s %s to %s %w", probe.peer, probe.source, probe.target, err)
	}
	if loss != 100 {
		return fmt.Errorf("off-policy ping from %s %s to %s lost %g%%, want 100%% loss: %s",
			probe.peer, probe.source, probe.target, loss, output)
	}
	blockedAfter, err := l.xfrmStat(ctx, block)
	if err != nil {
		return err
	}
	if blockedAfter < blockedBefore+addressGroupOffPolicyCount {
		return fmt.Errorf("ze's %s rose from %d to %d for %d off-policy echoes from %s to %s, so the SPD did not block them",
			block, blockedBefore, blockedAfter, addressGroupOffPolicyCount, probe.source, probe.target)
	}
	after, err := l.espCounters(ctx, espBothDirections)
	if err != nil {
		return err
	}
	for _, want := range espBothDirections {
		if err := requireESPStill(before[want.peer], after[want.peer], want); err != nil {
			return fmt.Errorf("off-policy echoes from %s to %s advanced SA counter: %w", probe.source, probe.target, err)
		}
	}
	return nil
}

func sortedKeys(set map[string]struct{}) []string {
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
