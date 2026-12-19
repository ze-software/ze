// Design: docs/architecture/api/architecture.md -- the implied report and the delivery edges these modes read
// Overview: bus_implied_fixtures.go -- busAssertImpliedDriver, which dispatches the modes below

package fixture

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	impliedModeDeliveryEdge = "delivery-edge"
	impliedModeSameWiring   = "same-wiring"
	impliedModeEndpoint     = "endpoint"

	deliveryEdgeWordFrom       = "from"
	deliveryEdgeWordOnly       = "only"
	sameWiringWordRequiresSend = "requires-send"
)

// deliveryEdgeQuery is the edge one `delivery-edge` call looks for.
type deliveryEdgeQuery struct {
	receiver   string
	message    string
	wantOrigin string
	// sender is empty when the call names none, and then any sender matches.
	sender string
	// only also refuses every edge of the message to the receiver, from any
	// sender, that has another origin.
	only bool
}

func parseDeliveryEdgeQuery(args []string) (deliveryEdgeQuery, error) {
	usage := errors.New("usage: plugin/bus-assert-implied delivery-edge <receiver> <message> <origin> [from <sender>] [only]")
	if len(args) < 3 {
		return deliveryEdgeQuery{}, usage
	}
	q := deliveryEdgeQuery{receiver: args[0], message: args[1], wantOrigin: args[2]}
	rest := args[3:]
	if len(rest) > 0 && rest[0] == deliveryEdgeWordFrom {
		if len(rest) < 2 {
			return deliveryEdgeQuery{}, usage
		}
		q.sender = rest[1]
		rest = rest[2:]
	}
	if len(rest) > 0 && rest[0] == deliveryEdgeWordOnly {
		q.only = true
		rest = rest[1:]
	}
	if len(rest) > 0 {
		return deliveryEdgeQuery{}, fmt.Errorf("unexpected word %q: %w", rest[0], usage)
	}
	return q, nil
}

// judgeDeliveryEdge passes when one edge matches the query. A row that stands
// for several destinations names no receiver, so it never counts as the edge,
// but `only` reads its destinations too.
func judgeDeliveryEdge(edges []busDeliveryEdgeView, q deliveryEdgeQuery) error {
	found := false
	for i := range edges {
		e := &edges[i]
		if e.Message != q.message {
			continue
		}
		named := e.ReceiverPath == q.receiver
		reaches := named || slices.Contains(e.Destinations, q.receiver)
		if q.only && reaches && e.Origin != q.wantOrigin {
			return fmt.Errorf("an edge of %s to %s has origin %q, want %q alone: %+v",
				q.message, q.receiver, e.Origin, q.wantOrigin, *e)
		}
		if !named {
			continue
		}
		if q.sender != "" && e.SenderPath != q.sender {
			continue
		}
		if e.Origin == q.wantOrigin {
			found = true
		}
	}
	if !found {
		return fmt.Errorf("no edge of %s to %s with origin %q (sender %q) in show event delivery: %+v",
			q.message, q.receiver, q.wantOrigin, q.sender, edges)
	}
	return nil
}

// busAssertDeliveryEdge reads `show event delivery | json` once and judges it.
func busAssertDeliveryEdge(ctx context.Context, args []string) error {
	q, err := parseDeliveryEdgeQuery(args)
	if err != nil {
		return err
	}
	code, out, stderr, err := runZeCLICaptured(ctx, cliCmdShowEventDeliveryJSON)
	if err != nil {
		return fmt.Errorf("run %s: %w", cliCmdShowEventDeliveryJSON, err)
	}
	if code != 0 {
		return fmt.Errorf("%s exited %d: %s", cliCmdShowEventDeliveryJSON, code, strings.TrimSpace(stderr))
	}
	var answer busDeliveryResponseView
	if err := json.Unmarshal([]byte(out), &answer); err != nil {
		return fmt.Errorf("decode %s: %w\n%s", cliCmdShowEventDeliveryJSON, err, out)
	}
	if err := judgeDeliveryEdge(answer.Edges, q); err != nil {
		return err
	}
	var tb textbuf.Buffer
	return tb.Str("OK: delivery edge ").Str(q.message).Str(" to ").Str(q.receiver).
		Str(" origin=").Str(q.wantOrigin).Byte('\n').StdOut()
}

// impliedWiringRule is the part of a rule two participants can share: what
// moves, why, and between whom. The source names the participant itself.
type impliedWiringRule struct {
	message string
	origin  string
	targets []string
}

func impliedWiring(rules []config.ImpliedDirectionRule) []impliedWiringRule {
	out := make([]impliedWiringRule, 0, len(rules))
	for i := range rules {
		out = append(out, impliedWiringRule{
			message: rules[i].Message,
			origin:  rules[i].Origin,
			targets: slices.Sorted(slices.Values(rules[i].Targets)),
		})
	}
	slices.SortFunc(out, func(a, b impliedWiringRule) int {
		return cmp.Or(
			strings.Compare(a.message, b.message),
			strings.Compare(a.origin, b.origin),
			slices.Compare(a.targets, b.targets),
		)
	})
	return out
}

func equalImpliedWiringRule(a, b impliedWiringRule) bool {
	if a.message != b.message {
		return false
	}
	if a.origin != b.origin {
		return false
	}
	return slices.Equal(a.targets, b.targets)
}

// judgeSameWiring passes when both participants send and receive the same
// messages, with the same origins and targets, and one of the sends is the
// required one. Two participants with no rule at all are equal, so the required
// send is what stops an empty report from passing.
func judgeSameWiring(a, b *config.ImpliedParticipant, requiredSend string) error {
	sendA, sendB := impliedWiring(a.Send), impliedWiring(b.Send)
	if !slices.EqualFunc(sendA, sendB, equalImpliedWiringRule) {
		return fmt.Errorf("send rules differ:\n  %s: %+v\n  %s: %+v", a.Path, sendA, b.Path, sendB)
	}
	receiveA, receiveB := impliedWiring(a.Receive), impliedWiring(b.Receive)
	if !slices.EqualFunc(receiveA, receiveB, equalImpliedWiringRule) {
		return fmt.Errorf("receive rules differ:\n  %s: %+v\n  %s: %+v", a.Path, receiveA, b.Path, receiveB)
	}
	hasRequired := func(rule impliedWiringRule) bool { return rule.message == requiredSend }
	if !slices.ContainsFunc(sendB, hasRequired) {
		return fmt.Errorf("%s has no send rule for %s: %+v", b.Path, requiredSend, sendB)
	}
	return nil
}

// busAssertSameWiring compares one participant of each of two snapshots that
// `snapshot-implied` wrote.
func busAssertSameWiring(args []string) error {
	usage := errors.New("usage: plugin/bus-assert-implied same-wiring <file-a> <path-a> <file-b> <path-b> requires-send <message>")
	if len(args) != 6 {
		return usage
	}
	if args[4] != sameWiringWordRequiresSend {
		return usage
	}
	a, err := loadParticipantSnapshot(args[0], args[1])
	if err != nil {
		return err
	}
	b, err := loadParticipantSnapshot(args[2], args[3])
	if err != nil {
		return err
	}
	if err := judgeSameWiring(a, b, args[5]); err != nil {
		return err
	}
	var tb textbuf.Buffer
	return tb.Str("OK: ").Str(a.Path).Str(" and ").Str(b.Path).Str(" have the same wiring\n").StdOut()
}

// judgeImpliedEndpoint passes when an implied endpoint has the name, or runs
// the compiled-in plugin of that name.
func judgeImpliedEndpoint(endpoints []config.ImpliedEndpoint, name string) error {
	for i := range endpoints {
		if endpoints[i].Name == name {
			return nil
		}
		if endpoints[i].CompiledPlugin == name {
			return nil
		}
	}
	return fmt.Errorf("endpoint %q not found in implied.endpoints: %+v", name, endpoints)
}

// busAssertImpliedEndpoint reads the running implied report once.
func busAssertImpliedEndpoint(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: plugin/bus-assert-implied endpoint <name>")
	}
	report, _, err := readRunningImplied(ctx)
	if err != nil {
		return err
	}
	if err := judgeImpliedEndpoint(report.Endpoints, args[0]); err != nil {
		return err
	}
	var tb textbuf.Buffer
	return tb.Str("OK: implied endpoint ").Str(args[0]).Byte('\n').StdOut()
}
