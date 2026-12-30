// Design: docs/architecture/core-design.md -- modular remote host queue priority rules

// Package priority implements `le coord host priority`: inspect, update, and
// clean priority rules for remote compile host queues.
package priority

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/coord"
	"github.com/ze-software/ze/internal/le/coord/host"
	leaction "github.com/ze-software/ze/internal/le/le/action"
)

const (
	areaName = "coord host priority"

	verbList  = "list"
	verbSet   = "set"
	verbClean = "clean"

	kwHost     = "host"
	kwName     = "name"
	kwKeywords = "keywords"
	kwAgents   = "agents"
	kwPriority = "priority"
	kwReplace  = "replace"
)

// RuleListReport is the structured answer of `le coord host priority list`.
type RuleListReport struct {
	Host  string               `json:"host"`
	Rules []coord.PriorityRule `json:"rules"`
}

// Text renders RuleListReport for operators.
func (r RuleListReport) Text() string {
	if len(r.Rules) == 0 {
		return fmt.Sprintf("Host %s priority rules: none (FIFO with aging)\n", r.Host)
	}
	var tb textbuf.Buffer
	fmt.Fprintf(&tb, "Host %s priority rules (%d):\n", r.Host, len(r.Rules))
	for _, rule := range r.Rules {
		kws := strings.Join(rule.Keywords, ",")
		if kws == "" {
			kws = "-"
		}
		agents := strings.Join(rule.Agents, ",")
		if agents == "" {
			agents = "-"
		}
		fmt.Fprintf(&tb, "  %-14s prio=%-4d keywords=%s agents=%s\n", rule.Name, rule.Priority, kws, agents)
	}
	return tb.String()
}

// RuleMutationReport is the structured answer of `set` and `clean`.
type RuleMutationReport struct {
	Host      string               `json:"host"`
	Rules     []coord.PriorityRule `json:"rules"`
	Reordered bool                 `json:"reordered"`
	Removed   int                  `json:"removed,omitempty"`
}

// Text renders RuleMutationReport for operators.
func (r RuleMutationReport) Text() string {
	var tb textbuf.Buffer
	fmt.Fprintf(&tb, "Host %s rules updated (count=%d, removed=%d, reordered=%v)\n",
		r.Host, len(r.Rules), r.Removed, r.Reordered)
	return tb.String()
}

func area() leaction.Area {
	return leaction.New(areaName,
		leaction.Action{
			Verb:    verbList,
			Default: true,
			Summary: "list priority rules for a remote host queue",
			Why:     "list active priority matching rules for a remote build host queue",
			Parameters: []leaction.Parameter{
				{Keyword: kwHost, Kind: leaction.KindLabel, Value: kwHost, Requirement: leaction.Optional,
					Help: "remote host pool name (defaults to claude)"},
			},
			AnswerArgs: answerList,
		},
		leaction.Action{
			Verb:    verbSet,
			Does:    "run",
			Summary: "add or update a host queue priority rule",
			Why:     "add or replace a modular priority rule and re-sort queued auto-priority waiters",
			Parameters: []leaction.Parameter{
				{Keyword: kwHost, Kind: leaction.KindLabel, Value: kwHost, Requirement: leaction.Required,
					Help: "remote host pool name"},
				{Keyword: kwName, Kind: leaction.KindLabel, Value: kwName, Requirement: leaction.Required,
					Help: "rule name (for example vpp, fleet, bgp)"},
				{Keyword: kwKeywords, Kind: leaction.KindList, Value: kwKeywords, Requirement: leaction.Optional,
					Help: "comma-separated substrings matched on purpose/spec/paths"},
				{Keyword: kwAgents, Kind: leaction.KindList, Value: kwAgents, Requirement: leaction.Optional,
					Help: "comma-separated exact agent names"},
				{Keyword: kwPriority, Kind: leaction.KindUint, Value: kwPriority, Requirement: leaction.Optional,
					Help: "numeric priority (higher runs first; default 10)"},
				{Keyword: kwReplace, Kind: leaction.KindSwitch,
					Help: "replace all existing rules on this host with this rule"},
			},
			AnswerArgs: answerSet,
		},
		leaction.Action{
			Verb:    verbClean,
			Summary: "remove one priority rule or clear all rules",
			Why:     "remove a named priority rule or clear all priority rules on a host back to FIFO",
			Parameters: []leaction.Parameter{
				{Keyword: kwHost, Kind: leaction.KindLabel, Value: kwHost, Requirement: leaction.Required,
					Help: "remote host pool name"},
				{Keyword: kwName, Kind: leaction.KindLabel, Value: kwName, Requirement: leaction.Optional,
					Help: "rule name to remove (omit to clear all rules)"},
			},
			AnswerArgs: answerClean,
		},
	)
}

// Actions answers the command table.
func Actions() leaction.List { return area().Actions() }

// Subs answers the one-line command summary.
func Subs() string { return area().Subs() }

// Answer dispatches `le coord host priority`.
func Answer(args []string) (any, int) { return area().Answer(args) }

func answerList(args leaction.Arguments) (any, int) {
	dir, ok := host.StateDirOrReport()
	if !ok {
		return nil, 2
	}
	hostName := coord.DefaultHost
	if args.Has(kwHost) {
		hostName = args.One(kwHost)
	}
	var report RuleListReport
	err := coord.WithState(dir, func(st *coord.State) (bool, error) {
		hs := coord.EnsureHost(st, hostName)
		report = RuleListReport{
			Host:  hostName,
			Rules: append([]coord.PriorityRule(nil), hs.PriorityRules...),
		}
		return false, nil
	})
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"coord host priority list failed",
			"could not read priority rules from coordination state",
			"check "+dir+" permissions and retry"))
		return nil, 1
	}
	return report, 0
}

func answerSet(args leaction.Arguments) (any, int) {
	if !args.Has(kwHost) || !args.Has(kwName) {
		return nil, area().Refuse(verbSet, opererr.New(
			"coord host priority set needs host <host> and name <name>",
			"a rule belongs to a named host and has a unique rule name",
			"./le coord host priority set host claude name vpp keywords vpp,dpdk priority 10"))
	}
	dir, ok := host.StateDirOrReport()
	if !ok {
		return nil, 2
	}
	hostName := args.One(kwHost)
	name := strings.ToLower(strings.TrimSpace(args.One(kwName)))
	var kws []string
	for _, raw := range args.Values(kwKeywords) {
		for item := range strings.SplitSeq(raw, ",") {
			if tok := strings.ToLower(strings.TrimSpace(item)); tok != "" {
				kws = append(kws, tok)
			}
		}
	}
	var agents []string
	for _, raw := range args.Values(kwAgents) {
		for item := range strings.SplitSeq(raw, ",") {
			if tok := strings.TrimSpace(item); tok != "" {
				agents = append(agents, tok)
			}
		}
	}
	if len(kws) == 0 && len(agents) == 0 {
		kws = []string{name}
	}
	prio := coord.DefaultHighPriority
	if args.Has(kwPriority) {
		parsed, err := strconv.Atoi(args.One(kwPriority))
		if err != nil {
			return nil, area().Refuse(verbSet, err)
		}
		prio = parsed
	}
	newRule := coord.PriorityRule{
		Name:     name,
		Keywords: kws,
		Agents:   agents,
		Priority: prio,
	}

	var report RuleMutationReport
	err := coord.WithState(dir, func(st *coord.State) (bool, error) {
		hs := coord.EnsureHost(st, hostName)
		var rules []coord.PriorityRule
		if args.Has(kwReplace) {
			rules = []coord.PriorityRule{newRule}
		} else {
			for _, existing := range hs.PriorityRules {
				if existing.Name != name {
					rules = append(rules, existing)
				}
			}
			rules = append(rules, newRule)
		}
		hs.PriorityRules = host.NormalizePriorityRules(rules)
		reordered := host.RecomputeQueuePriorities(st, hs, float64(time.Now().UnixNano())/float64(time.Second))
		report = RuleMutationReport{
			Host:      hostName,
			Rules:     append([]coord.PriorityRule(nil), hs.PriorityRules...),
			Reordered: reordered,
		}
		return true, nil
	})
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"coord host priority set failed",
			"could not update host priority rules",
			"check "+dir+" permissions and retry"))
		return nil, 1
	}
	return report, 0
}

func answerClean(args leaction.Arguments) (any, int) {
	if !args.Has(kwHost) {
		return nil, area().Refuse(verbClean, opererr.New(
			"coord host priority clean needs host <host>",
			"specify which host queue's priority rules to clean",
			"./le coord host priority clean host claude"))
	}
	dir, ok := host.StateDirOrReport()
	if !ok {
		return nil, 2
	}
	hostName := args.One(kwHost)
	targetName := strings.ToLower(strings.TrimSpace(args.One(kwName)))

	var report RuleMutationReport
	err := coord.WithState(dir, func(st *coord.State) (bool, error) {
		hs := coord.EnsureHost(st, hostName)
		before := len(hs.PriorityRules)
		if targetName == "" {
			hs.PriorityRules = []coord.PriorityRule{}
		} else {
			kept := make([]coord.PriorityRule, 0, len(hs.PriorityRules))
			for _, r := range hs.PriorityRules {
				if r.Name != targetName {
					kept = append(kept, r)
				}
			}
			hs.PriorityRules = kept
		}
		removed := before - len(hs.PriorityRules)
		reordered := host.RecomputeQueuePriorities(st, hs, float64(time.Now().UnixNano())/float64(time.Second))
		report = RuleMutationReport{
			Host:      hostName,
			Rules:     append([]coord.PriorityRule(nil), hs.PriorityRules...),
			Reordered: reordered,
			Removed:   removed,
		}
		return removed > 0 || reordered, nil
	})
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"coord host priority clean failed",
			"could not update host priority rules",
			"check "+dir+" permissions and retry"))
		return nil, 1
	}
	return report, 0
}
