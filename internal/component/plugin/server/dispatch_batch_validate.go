// Design: docs/architecture/api/process-protocol.md -- batch validation reaches its actual receive-store owner.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// batchValidateFields is the number of arguments one decision takes in
// rpc.BatchValidateCommand.
const batchValidateFields = 9

// dispatchBatchValidation sends the decisions to the receive store, one command
// for each network instance they name, and adds the results. One command reaches
// the store of one instance, so a command cannot carry the decisions of two. The
// order of the decisions is kept inside each instance. The dispatcher captures
// the exact RegisteredCommand.Process and connection of each command; a default
// plugin name or process-global callback cannot choose another store.
//
// Every decision is checked before any command is sent: one refused decision
// sends nothing. It writes the resolved instance into each decision.
//
// A result means that every decision is confirmed. When a command fails, the
// commands of the other instances are still sent, because a route whose verdict
// is lost can become eligible, and the error names each instance that is not
// confirmed. The commands run one after another in ctx, which bounds them
// together. Once it ends, the remaining instances are sent nothing and are named
// as not confirmed.
func (s *Server) dispatchBatchValidation(ctx context.Context, proc *process.Process, decisions []rpc.ValidationDecision) (*rpc.BatchValidateResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.dispatcher == nil {
		return nil, opererr.New("RPKI validation has no registered received-route store",
			"Pending routes cannot be validated; configure a receive-store process serving "+rpc.BatchValidateCommand+" before restarting Ze", "ze request restart")
	}
	for i := range decisions {
		resolved, err := enforceEndpointNetworkInstance(proc, decisions[i].NetworkInstance)
		if err != nil {
			return nil, err
		}
		if decisions[i].Accept && decisions[i].Ineligible {
			return nil, opererr.New("RPKI validation decision "+strconv.Itoa(i)+" both accepts and excludes the same route",
				"No decision in this batch was sent; the validator must choose exactly one action", "ze show errors")
		}
		decisions[i].NetworkInstance = resolved
	}
	groups := networkinstance.GroupByInstance(decisions, decisionInstance)
	if len(groups) == 0 {
		// An empty batch still asks whether the store answers.
		instance := ""
		if proc != nil {
			instance = normalizePeerInstance(proc.NetworkInstance())
		}
		return s.sendBatchValidation(ctx, proc, instance, nil)
	}
	if len(groups) == 1 {
		return s.sendBatchValidation(ctx, proc, groups[0].Instance, groups[0].Items)
	}

	total := &rpc.BatchValidateResult{}
	var unconfirmed []networkinstance.Group[rpc.ValidationDecision]
	var causes []error
	for _, group := range groups {
		err := ctx.Err()
		if err == nil {
			var part *rpc.BatchValidateResult
			part, err = s.sendBatchValidation(ctx, proc, group.Instance, group.Items)
			if err == nil {
				total.Accepted += part.Accepted
				total.Rejected += part.Rejected
				total.Early += part.Early
				total.Dropped += part.Dropped
				continue
			}
		}
		unconfirmed = append(unconfirmed, group)
		causes = append(causes, err)
	}
	if len(unconfirmed) != 0 {
		return nil, unconfirmedInstances(unconfirmed, len(decisions), errors.Join(causes...))
	}
	return total, nil
}

// decisionInstance is the instance dispatchBatchValidation resolved.
func decisionInstance(decision *rpc.ValidationDecision) string { return decision.NetworkInstance }

// unconfirmedInstances is the error of a batch that failed in some of its
// network instances. It names them, so a caller does not take the whole batch
// for lost, nor for confirmed.
func unconfirmedInstances(groups []networkinstance.Group[rpc.ValidationDecision], sent int, cause error) error {
	lost := 0
	for i := range groups {
		lost += len(groups[i].Items)
	}
	var problem textbuf.Buffer
	problem.Str("The received-route store did not confirm ").Int(int64(lost)).Str(" of ").Int(int64(sent)).
		Str(" RPKI validation decisions, those of network instance ")
	for i := range groups {
		if i > 0 {
			problem.Str(", ")
		}
		name := groups[i].Instance
		if name == "" {
			name = networkinstance.DefaultName
		}
		problem.Str(name).Str(" (").Int(int64(len(groups[i].Items))).Byte(')')
	}
	return opererr.Wrap(cause, problem.String(),
		"The routes of these instances can keep an earlier validation state; any other instance in the batch is confirmed", "ze show errors")
}

// sendBatchValidation sends one complete command, whose decisions all belong to
// instance, and answers the result of the store.
func (s *Server) sendBatchValidation(ctx context.Context, proc *process.Process, instance string, decisions []rpc.ValidationDecision) (*rpc.BatchValidateResult, error) {
	args := make([]string, 0, len(decisions)*batchValidateFields)
	for i := range decisions {
		decision := &decisions[i]
		action := "r"
		if decision.Accept {
			action = "a"
		} else if decision.Ineligible {
			action = "i"
		}
		args = append(args, action, decision.PeerAddr, decision.Family, decision.Prefix,
			strconv.FormatUint(uint64(decision.PathID), 10), strconv.FormatUint(uint64(decision.ValState), 10),
			strconv.FormatUint(decision.MsgID, 10), strconv.FormatUint(decision.PeerOwner, 10), strconv.FormatUint(decision.ConnectionID, 10))
	}
	out, err := s.dispatchCommandArgsInInstance(ctx, proc, instance, rpc.BatchValidateCommand, args, "")
	if err != nil {
		return nil, err
	}
	if out == nil {
		return nil, opererr.New("The received-route store answered no RPKI validation result",
			"The whole command remains unconfirmed; inspect the receive-store error before retrying", "ze show errors")
	}
	if out.Status != rpc.StatusDone || out.Error != "" {
		return nil, opererr.Wrap(errors.New(out.Error), "The received-route store refused the RPKI validation batch",
			"A partial or failed command cannot acknowledge validation of these routes", "ze show errors")
	}
	var result *rpc.BatchValidateResult
	if err := json.Unmarshal(out.Data, &result); err != nil {
		return nil, opererr.Wrap(err, "The received-route store returned an unreadable RPKI validation result",
			"The whole command remains unconfirmed; inspect the receive-store error before retrying", "ze show errors")
	}
	if result == nil {
		return nil, opererr.New("The received-route store answered no RPKI validation result",
			"A null result cannot acknowledge validation of these routes", "ze show errors")
	}
	return result, nil
}
