// Design: docs/architecture/api/process-protocol.md -- effective policy through registered commands.
package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// prefix82Withdrawn is the route the dry-run UPDATEs withdraw explicitly.
const prefix82Withdrawn = "10.82.200.0/24"

type rfc8212PolicyProjection struct {
	Filters []any  `json:"filters"`
	Final   string `json:"final"`
	Source  string `json:"final-source"`
}

func rfc8212PolicyStatus(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("RFC8212 status observer needs the runner BGP port")
	}
	return Observe(ctx, "rfc8212-policy-status", &sdk.Registration{}, func(ctx context.Context, plugin *sdk.Plugin) error {
		if !waitPeersEOR03(ctx, plugin, 4) {
			return errors.New("status peers did not establish")
		}
		// Connect without sending OPEN. The real accept path creates a dynamic
		// peer, but no remote AS has been negotiated or guessed by this fixture.
		dialer := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP("127.0.0.6")}}
		conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.5", args[0]))
		if err != nil {
			return err
		}
		defer conn.Close() //nolint:errcheck // Closing the deliberately incomplete session is cleanup.
		if !Poll(ctx, 60, liveStagesPollDelay, func() bool {
			rows, err := peerRows03(ctx, plugin, "127.0.0.6")
			return err == nil && len(rows) == 1
		}) {
			return errors.New("dynamic accept did not publish the unresolved peer")
		}
		for _, row := range []struct{ peer, final, source, action string }{
			{addrLoopback, actionDeny, "rfc8212", actionReject},
			{addrLoopbackSecond, actionAccept, "", actionAccept},
			{addrLoopbackThird, actionDeny, "", actionReject},
			{addrLoopbackFourth, "", "", actionAccept},
			{"127.0.0.6", rfc8212VerdictUndetermined, "", rfc8212VerdictUndetermined},
		} {
			for _, direction := range []string{rfc8212DirectionImport, directionExport} {
				final := row.final
				if row.peer == "127.0.0.6" && direction == rfc8212DirectionImport {
					final = actionAccept
				}
				if err := rfc8212PolicyStatusDirection(ctx, plugin, row.peer, direction, final, row.source, row.action); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func rfc8212PolicyProjectionCheck(policy *rfc8212PolicyProjection, final, source string) error {
	if policy == nil {
		if final == "" {
			return nil
		}
		return fmt.Errorf("missing effective policy: want final=%s source=%s", final, source)
	}
	if policy.Final != final {
		return fmt.Errorf("policy final=%q, want %q", policy.Final, final)
	}
	if policy.Source != source {
		return fmt.Errorf("policy source=%q, want %q", policy.Source, source)
	}
	return nil
}

func rfc8212PolicyStatusDirection(ctx context.Context, plugin *sdk.Plugin, peer, direction, final, source, action string) error {
	type chainEntry struct {
		Import *rfc8212PolicyProjection `json:"import"`
		Export *rfc8212PolicyProjection `json:"export"`
	}
	for _, suffix := range []string{"", " | json"} {
		command := "show policy chain " + direction + " | limit peer " + peer + suffix
		// Both forms answer the chains under `chains`: the `| limit peer`
		// stage shaped the answer, so the engine injects its pipe metadata
		// beside `chains` before `| json` formats it, and `| json` unwraps only
		// a single-key answer (injectPipeMeta, applyJSON,
		// internal/component/command/pipe.go).
		var chain struct {
			Chains []chainEntry `json:"chains"`
		}
		status, err := Dispatch(ctx, plugin, command, &chain)
		if err != nil {
			return fmt.Errorf("%s: %w", command, err)
		}
		if status != statusDone {
			return fmt.Errorf("%s status=%s", command, status)
		}
		chains := chain.Chains
		if len(chains) != 1 {
			return fmt.Errorf("%s chains=%v", command, chains)
		}
		policy := chains[0].Import
		if direction == directionExport {
			policy = chains[0].Export
		}
		if err := rfc8212PolicyProjectionCheck(policy, final, source); err != nil {
			return fmt.Errorf("%s: %w", command, err)
		}
		if direction == rfc8212DirectionImport {
			if policy == nil {
				return fmt.Errorf("%s lost automatic loop filter", command)
			}
			if len(policy.Filters) == 0 {
				return fmt.Errorf("%s lost automatic loop filter", command)
			}
		}
	}
	type detailPeer struct {
		Address string                   `json:"address"`
		Import  *rfc8212PolicyProjection `json:"import-policy"`
		Export  *rfc8212PolicyProjection `json:"export-policy"`
	}
	// `show bgp peer` answers its rows as a list, and `| limit peer` wraps
	// that list with its pipe metadata (bgpPeerRowsAnswer reads both).
	var detail json.RawMessage
	status, err := Dispatch(ctx, plugin, bgpPeerRowsCommand(peer), &detail)
	if err != nil {
		return err
	}
	if status != statusDone {
		return fmt.Errorf("detail %s status=%s", peer, status)
	}
	rows, err := bgpPeerRowsAnswer(detail)
	if err != nil {
		return fmt.Errorf("detail %s: %w", peer, err)
	}
	var match map[string]any
	for _, candidate := range rows {
		if candidate[fieldAddress] == peer {
			match = candidate
			break
		}
	}
	if match == nil {
		return fmt.Errorf("detail omitted %s", peer)
	}
	encoded, err := json.Marshal(match)
	if err != nil {
		return fmt.Errorf("detail %s: encode row: %w", peer, err)
	}
	var row detailPeer
	if err := json.Unmarshal(encoded, &row); err != nil {
		return fmt.Errorf("detail %s: decode row: %w", peer, err)
	}
	policy := row.Import
	if direction == directionExport {
		policy = row.Export
	}
	if err := rfc8212PolicyProjectionCheck(policy, final, source); err != nil {
		return fmt.Errorf("detail %s %s: %w", peer, direction, err)
	}
	dryRunAction := action
	dryRunFinal := final
	dryRunSource := source
	if peer == addrLoopbackFourth && direction == directionExport && final == "" {
		// Commit 29f722afd9: default export dry-run simulates a learned route,
		// which an iBGP peer without an explicit export policy rejects with
		// final-source learned-export.
		dryRunAction = actionReject
		dryRunFinal = actionDeny
		dryRunSource = "learned-export-policy"
	}
	// On import a rejecting final is a denial that is not a teardown, so the
	// dry-run shows what the live path delivers (dryRunImportDenial): an UPDATE
	// that announces a route becomes the withdrawal of every route it names,
	// its explicit withdrawals first, reported as withdraw. deniedImportText is
	// that withdrawal; a pure withdrawal stays accept and has none.
	importDenied := direction == rfc8212DirectionImport && dryRunAction == actionReject
	for _, update := range []struct{ name, wire, action, deniedImportText string }{
		{"announce", "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF002F02000000144001010040020602010000FDE9400304C0000201180A5201", dryRunAction,
			"nlri del " + prefix82First},
		{"withdraw", "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF001B020004180A52C80000", actionAccept, ""},
		{"mixed", "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF0033020004180A52C800144001010040020602010000FDE9400304C0000201180A5201", rfc8212ActionModify,
			"nlri del " + prefix82Withdrawn + " " + prefix82First},
	} {
		want := update.action
		if dryRunAction == rfc8212VerdictUndetermined {
			want = dryRunAction
		}
		if update.name == "mixed" && dryRunAction == actionAccept {
			want = actionAccept
		}
		wantText := ""
		if importDenied {
			if update.deniedImportText != "" {
				want = actionWithdraw
				wantText = update.deniedImportText
			}
		}
		var result struct {
			Action string                   `json:"action"`
			Text   string                   `json:"text-after"`
			Trace  []any                    `json:"trace"`
			Policy *rfc8212PolicyProjection `json:"policy"`
		}
		command := "show policy test " + direction + " update " + update.wire + " | limit peer " + peer
		status, err := Dispatch(ctx, plugin, command, &result)
		if err != nil {
			return err
		}
		if status != statusDone {
			return fmt.Errorf("%s status=%s", command, status)
		}
		if result.Action != want {
			return fmt.Errorf("%s %s %s action=%s, want %s", peer, direction, update.name, result.Action, want)
		}
		if err := rfc8212PolicyProjectionCheck(result.Policy, dryRunFinal, dryRunSource); err != nil {
			return fmt.Errorf("dryrun %s %s: %w", peer, direction, err)
		}
		if want == rfc8212VerdictUndetermined {
			if len(result.Trace) != 0 {
				return errors.New("unknown AS executed filters")
			}
			if result.Text != "" {
				return errors.New("unknown AS fabricated a resulting route")
			}
		}
		if want == actionReject && result.Text != "" {
			return fmt.Errorf("denied announcement survived: %s", result.Text)
		}
		if want == actionWithdraw {
			if result.Text != wantText {
				return fmt.Errorf("%s %s %s text-after=%q, want %q", peer, direction, update.name, result.Text, wantText)
			}
		}
		if want == rfc8212ActionModify {
			if err := rfc8212WithdrawalOnly(result.Text); err != nil {
				return fmt.Errorf("%s %s mixed: %w", peer, direction, err)
			}
			// Only the export path shows modify, and it keeps the explicit
			// withdrawals alone: the denied route is not withdrawn there.
			if strings.Contains(result.Text, prefix82First) {
				return fmt.Errorf("denied mixed announcement survived: %s", result.Text)
			}
			if !strings.Contains(result.Text, prefix82Withdrawn) {
				return fmt.Errorf("mixed withdrawal disappeared: %s", result.Text)
			}
		}
		if update.name == "withdraw" && want == actionAccept && !strings.Contains(result.Text, prefix82Withdrawn) {
			return fmt.Errorf("explicit withdrawal disappeared: %s", result.Text)
		}
	}
	return nil
}

// rfc8212WithdrawalOnly refuses a resulting route that announces anything: an
// "nlri add" block, or a path attribute, which the display renders ahead of
// the NLRI blocks, so a withdrawal-only text opens with "nlri ".
func rfc8212WithdrawalOnly(text string) error {
	if strings.Contains(text, "nlri add") {
		return fmt.Errorf("resulting route announces a prefix: %s", text)
	}
	if !strings.HasPrefix(text, "nlri ") {
		return fmt.Errorf("resulting route carries a path attribute: %s", text)
	}
	return nil
}
