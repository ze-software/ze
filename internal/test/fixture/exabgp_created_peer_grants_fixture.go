// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: register_exabgp_created_peer_grants.go -- the registration of this check
// Related: bus_implied_fixtures.go -- runZeCLICaptured, findImpliedParticipant

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	createdPeerGrantsUsage = "usage: exabgp/created-peer-grants <address> granted <endpoint> [<endpoint>...] refused <endpoint> [<endpoint>...]"
	// createdPeerSource opens the source of a send rule that creating a peer
	// added to an endpoint.
	createdPeerSource = "peer creation of"
)

// createdPeerGrants is one parsed command line: the created peer, the endpoints
// its creation lets announce to it, and those it does not.
type createdPeerGrants struct {
	address string
	granted []string
	refused []string
}

// parseCreatedPeerGrants requires both lists, because a check with no refused
// endpoint passes when the creation granted every endpoint.
func parseCreatedPeerGrants(args []string) (createdPeerGrants, error) {
	if len(args) < 2 {
		return createdPeerGrants{}, errors.New(createdPeerGrantsUsage)
	}
	call := createdPeerGrants{address: args[0]}
	var list *[]string
	for _, word := range args[1:] {
		switch word {
		case "granted":
			list = &call.granted
		case "refused":
			list = &call.refused
		default: // an endpoint name, or a word before either keyword
			if list == nil {
				return createdPeerGrants{}, fmt.Errorf("unexpected word %q; %s", word, createdPeerGrantsUsage)
			}
			*list = append(*list, word)
		}
	}
	if len(call.granted) == 0 {
		return createdPeerGrants{}, errors.New("no granted endpoint; " + createdPeerGrantsUsage)
	}
	if len(call.refused) == 0 {
		return createdPeerGrants{}, errors.New("no refused endpoint; " + createdPeerGrantsUsage)
	}
	return call, nil
}

// createdPeerSendRules answers the UPDATE send rules of one endpoint that target
// address. An endpoint the report does not hold is an error, never an endpoint
// with no grant.
func createdPeerSendRules(participants []config.ImpliedParticipant, endpoint, address string) ([]config.ImpliedDirectionRule, error) {
	participant, err := findImpliedParticipant(participants, busEndpointPath(endpoint))
	if err != nil {
		return nil, err
	}
	var rules []config.ImpliedDirectionRule
	for _, rule := range participant.Send {
		if rule.Message != busMsgBGPUpdate {
			continue
		}
		for _, target := range rule.Targets {
			if strings.Contains(target, address) {
				rules = append(rules, rule)
				break
			}
		}
	}
	return rules, nil
}

// judgeCreatedPeerGrants checks every named endpoint: a granted one holds a rule
// that names the creation as its source, and a refused one holds no rule at all.
func judgeCreatedPeerGrants(participants []config.ImpliedParticipant, call createdPeerGrants) error {
	for _, endpoint := range call.granted {
		rules, err := createdPeerSendRules(participants, endpoint, call.address)
		if err != nil {
			return err
		}
		if len(rules) == 0 {
			return fmt.Errorf("endpoint %s has no %s send rule to the created peer %s", endpoint, busMsgBGPUpdate, call.address)
		}
		named := false
		for _, rule := range rules {
			if strings.Contains(rule.Source, createdPeerSource) {
				named = true
				break
			}
		}
		if !named {
			return fmt.Errorf("no send rule of endpoint %s to %s names %q as its source: %+v", endpoint, call.address, createdPeerSource, rules)
		}
	}
	for _, endpoint := range call.refused {
		rules, err := createdPeerSendRules(participants, endpoint, call.address)
		if err != nil {
			return err
		}
		if len(rules) != 0 {
			return fmt.Errorf("endpoint %s was not granted the created peer %s and holds %+v", endpoint, call.address, rules)
		}
	}
	return nil
}

// exabgpCreatedPeerGrantsDriver implements
// `le test fixture exabgp/created-peer-grants`. It reads the running config once:
// the caller runs it after the created peer took its route, so every grant the
// creation makes is already there.
func exabgpCreatedPeerGrantsDriver(ctx context.Context, args []string) error {
	call, err := parseCreatedPeerGrants(args)
	if err != nil {
		return err
	}
	code, answer, stderr, err := runZeCLICaptured(ctx, cliCmdShowRunningImpliedJSON)
	if err != nil {
		return fmt.Errorf("run %s: %w", cliCmdShowRunningImpliedJSON, err)
	}
	if code != 0 {
		return fmt.Errorf("%s exited %d: %s", cliCmdShowRunningImpliedJSON, code, strings.TrimSpace(stderr))
	}
	var envelope config.ImpliedEnvelope
	if err := json.Unmarshal([]byte(answer), &envelope); err != nil {
		return fmt.Errorf("decode %s: %w\n%s", cliCmdShowRunningImpliedJSON, err, answer)
	}
	if err := judgeCreatedPeerGrants(envelope.Implied.Participants, call); err != nil {
		return err
	}
	var tb textbuf.Buffer
	return tb.Str("OK: created peer ").Str(call.address).
		Str(" is granted to ").Str(strings.Join(call.granted, " ")).
		Str(" and not to ").Str(strings.Join(call.refused, " ")).Byte('\n').StdOut()
}
