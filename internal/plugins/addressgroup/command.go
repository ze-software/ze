// Design: docs/architecture/address-group-owner.md -- CLI command handlers (show/update/clear policy address-group)
// Related: register_cmd.go -- daemon forwarders and completion callbacks
// Related: owner.go -- serialized worker execution for update and clear

package addressgroup

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	statusDone              = "done"
	statusError             = "error"
	fixShowAddressGroupPipe = "show policy address-group | limit name <group>"
	defaultHistoryShowLimit = 50

	fieldGroup       = "group"
	fieldSource      = "source"
	fieldGeneration  = "generation"
	fieldStorage     = "storage"
	fieldEnforcement = "enforcement"
)

// showGroupRow is one row of `show policy address-group`, carrying scalar
// summary fields beside nested `members`, `registries`, and `history` trees.
type showGroupRow struct {
	Name          string          `json:"name"`
	Source        string          `json:"source"`
	URL           string          `json:"url,omitempty"`
	DNS           []string        `json:"dns,omitempty"`
	Countries     []string        `json:"country,omitempty"`
	MembersIPv4   int             `json:"members-ipv4"`
	MembersIPv6   int             `json:"members-ipv6"`
	FetchedAt     string          `json:"fetched-at,omitempty"`
	ValidatedAt   string          `json:"validated-at,omitempty"`
	LastOutcome   string          `json:"last-outcome,omitempty"`
	NextAttempt   string          `json:"next-attempt,omitempty"`
	StaleSince    string          `json:"stale-since,omitempty"`
	UnparsedLines int             `json:"unparsed-lines"`
	FirstBadLine  string          `json:"first-bad-line,omitempty"`
	Registries    []showRIRRow    `json:"registries,omitempty"`
	Members       showGroupDetail `json:"members"`
	History       []changeRecord  `json:"history"`
}

// showRIRRow reports the per-registry status nested under a country address
// group row in `show policy address-group` (AC-12).
type showRIRRow struct {
	Registry  string `json:"registry"`
	Source    string `json:"source"`
	FetchedAt string `json:"fetched-at,omitempty"`
	FileDate  string `json:"file-date,omitempty"`
	Records   int    `json:"records"`
	LastError string `json:"last-error,omitempty"`
}

type showGroupDetail struct {
	IPv4  []string         `json:"ipv4"`
	IPv6  []string         `json:"ipv6"`
	Names []showDNSNameRow `json:"names,omitempty"`
}

type showDNSNameRow struct {
	Name     string             `json:"name"`
	Families []showDNSFamilyRow `json:"families"`
}

type showDNSFamilyRow struct {
	Family       string   `json:"family"`
	Status       string   `json:"status"`
	Count        int      `json:"count"`
	Addresses    []string `json:"addresses"`
	LastResolved string   `json:"last-resolved,omitempty"`
	FailingSince string   `json:"failing-since,omitempty"`
}

type showAnswer struct {
	Groups []showGroupRow `json:"groups"`
}

func (o *owner) handleCommand(command string, args []string, pipe []sdk.PipeOperation) (string, any, error) {
	switch command {
	case cmdShowAddressGroup:
		return o.showAddressGroup(pipe)
	case cmdUpdateAddressGroup:
		return o.updateAddressGroup(args)
	case cmdClearAddressGroup:
		return o.clearAddressGroup(args)
	}
	return statusError, nil, errors.New("unknown command")
}

func (o *owner) showAddressGroup(pipe []sdk.PipeOperation) (string, any, error) {
	wanted, pipeErr := limitGroupNameFromPipe(pipe)
	if pipeErr != nil {
		return statusError, nil, pipeErr
	}

	o.mu.Lock()
	published := o.view.published
	rows := slices.Clone(o.view.rows)
	cfg := o.snapshotCfg
	o.mu.Unlock()

	if !published {
		return statusError, nil, errNotLoaded()
	}

	if wanted != "" {
		found := false
		var filtered []showGroupRow
		for i := range rows {
			row := &rows[i]
			if row.Name == wanted {
				filtered = append(filtered, *row)
				found = true
				break
			}
		}
		if !found {
			return statusError, nil, unknownGroupError(cfg, wanted)
		}
		rows = filtered
	}
	if rows == nil {
		rows = []showGroupRow{}
	}
	return statusDone, showAnswer{Groups: rows}, nil
}

func (o *owner) updateAddressGroup(args []string) (string, any, error) {
	if len(args) == 0 {
		return statusError, nil, opererr.New(
			"update policy address-group requires a group name",
			"Name a configured URL-, DNS-, or country-sourced policy address group to refresh.",
			"update policy address-group <name>",
		)
	}
	if args[0] == "" {
		return statusError, nil, opererr.New(
			"update policy address-group requires a non-empty group name",
			"Name a configured URL-, DNS-, or country-sourced policy address group to refresh.",
			"update policy address-group <name>",
		)
	}
	name := args[0]

	budget := 2 * fetchRequestTimeout
	o.mu.Lock()
	if g, ok := o.snapshotCfg.groupByName(name); ok && g.Source.Kind == sourceKindCountry {
		// Five RIRs may be refreshed sequentially (each bounded to
		// fetchRequestTimeout in refreshCountryGroupNow), so leave room for
		// one stalled RIR without starving the remaining four.
		budget = 6 * fetchRequestTimeout
	}
	o.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()

	ans := o.request(ctx, ownerRequest{
		run: func(runCtx context.Context) commandAnswer {
			changed, err := o.refreshGroupNow(runCtx, name)
			o.publishView(runCtx)
			if err != nil {
				return commandAnswer{status: statusError, err: err}
			}
			row := o.buildShowRow(runCtx, o.mustGroup(name), o.clock())
			out := map[string]any{
				fieldGroup:     row.Name,
				fieldSource:    row.Source,
				"changed":      changed,
				"members-ipv4": row.MembersIPv4,
				"members-ipv6": row.MembersIPv6,
				"last-outcome": row.LastOutcome,
			}
			return commandAnswer{status: statusDone, data: out}
		},
	})
	return ans.status, ans.data, ans.err
}

// clearAddressGroup executes AC-17:
//  1. Cancels any in-flight refresh for <name>.
//  2. Serializes on the worker to write a durable clear tombstone at a raised
//     generation, remove stored dataset/DNS answers, pause polling, and emit
//     address-group:dataset-stored.
//  3. Outside worker/store locks, calls the hidden firewall clear-barrier
//     command (30s timeout) and reports storage and enforcement outcomes
//     separately so a barrier failure or timeout is never reported as success.
func (o *owner) clearAddressGroup(args []string) (string, any, error) {
	if len(args) == 0 {
		return statusError, nil, opererr.New(
			"clear policy address-group requires a group name",
			"Name a configured URL-, DNS-, or country-sourced policy address group to clear.",
			"clear policy address-group <name>",
		)
	}
	if args[0] == "" {
		return statusError, nil, opererr.New(
			"clear policy address-group requires a non-empty group name",
			"Name a configured URL-, DNS-, or country-sourced policy address group to clear.",
			"clear policy address-group <name>",
		)
	}
	name := args[0]

	o.cancelGroupInFlight(name)

	ctx, cancel := context.WithTimeout(context.Background(), clearBarrierTimeout+10*time.Second)
	defer cancel()

	var gen uint32
	var alreadyTombstoned bool
	storageAns := o.request(ctx, ownerRequest{
		run: func(runCtx context.Context) commandAnswer {
			g, ok := o.cfg.groupByName(name)
			if !ok {
				return commandAnswer{status: statusError, err: unknownGroupError(o.cfg, name)}
			}
			var err error
			gen, alreadyTombstoned, err = o.writeClearTombstone(runCtx, g)
			o.publishView(runCtx)
			if err != nil {
				var tb textbuf.Buffer
				return commandAnswer{
					status: statusError,
					err: opererr.Wrap(err,
						tb.Str("clear policy address-group ").Str(name).Str(": storage clear failed").String(),
						"Could not persist the clear tombstone in the daemon state store; firewall enforcement was not updated.",
						clearFix(name),
					),
				}
			}
			return commandAnswer{status: statusDone}
		},
	})
	if storageAns.err != nil {
		return statusError, nil, storageAns.err
	}

	storageOutcome := "cleared"
	if alreadyTombstoned {
		storageOutcome = "tombstone-retained"
	}

	if o.barrier == nil {
		return statusDone, map[string]any{
			fieldGroup:       name,
			fieldGeneration:  gen,
			fieldStorage:     storageOutcome,
			fieldEnforcement: "not-connected",
		}, nil
	}

	barrierCtx, barrierCancel := context.WithTimeout(context.Background(), clearBarrierTimeout)
	defer barrierCancel()

	var genBuf textbuf.Buffer
	genText := genBuf.Uint(uint64(gen)).String()
	_, _, barrierErr := o.barrier.DispatchCommandArgs(
		barrierCtx,
		clearBarrierCommand,
		[]string{fieldGroup, name, fieldGeneration, genText},
		"",
	)
	if barrierErr != nil {
		var prob, why textbuf.Buffer
		prob.Str("clear policy address-group ").Str(name).Str(": storage ").Str(storageOutcome)
		prob.Str(", but firewall enforcement withdrawal failed")
		why.Str("The stored members were removed and a clear tombstone (generation ").Str(genText)
		why.Str(") was persisted, so polling stays paused; however the firewall clear-barrier did not confirm withdrawal: ")
		why.Err(barrierErr).Str(". Retry the clear command to repeat the barrier against the tombstone.")
		return statusError, map[string]any{
			fieldGroup:       name,
			fieldGeneration:  gen,
			fieldStorage:     storageOutcome,
			fieldEnforcement: "failed",
			"error":          barrierErr.Error(),
		}, opererr.New(prob.String(), why.String(), clearFix(name))
	}

	return statusDone, map[string]any{
		fieldGroup:       name,
		fieldGeneration:  gen,
		fieldStorage:     storageOutcome,
		fieldEnforcement: "confirmed",
	}, nil
}

func (o *owner) mustGroup(name string) groupConfig {
	g, ok := o.cfg.groupByName(name)
	if ok {
		return g
	}
	return groupConfig{Name: name}
}

func (o *owner) buildShowRow(ctx context.Context, g groupConfig, now time.Time) showGroupRow {
	row := showGroupRow{
		Name:      g.Name,
		Source:    g.Source.Kind,
		URL:       g.URL,
		DNS:       slices.Clone(g.DNSNames),
		Countries: slices.Clone(g.Countries),
		Members: showGroupDetail{
			IPv4: []string{},
			IPv6: []string{},
		},
		History: []changeRecord{},
	}

	ptr, hasPtr := o.pointers[g.Name]
	ds, hasDS := o.datasets[g.Name]
	active := hasPtr && policygroup.PointerMatchesSource(g.Name, &ptr, g.Source, policygroup.MatchModeStart)

	if active && hasDS {
		v4 := ds.IPv4()
		v6 := ds.IPv6()
		row.MembersIPv4 = len(v4)
		row.MembersIPv6 = len(v6)
		row.Members.IPv4 = make([]string, len(v4))
		for i, p := range v4 {
			row.Members.IPv4[i] = p.String()
		}
		row.Members.IPv6 = make([]string, len(v6))
		for i, p := range v6 {
			row.Members.IPv6[i] = p.String()
		}
		if !ptr.ValidatedAt.IsZero() {
			setGroupDataAgeMetric(g.Name, max(now.Sub(ptr.ValidatedAt).Seconds(), 0))
		}
	}

	if hasPtr {
		if !ptr.FetchedAt.IsZero() {
			row.FetchedAt = ptr.FetchedAt.UTC().Format(time.RFC3339)
		}
		if !ptr.ValidatedAt.IsZero() {
			row.ValidatedAt = ptr.ValidatedAt.UTC().Format(time.RFC3339)
		}
		if !ptr.StaleSince.IsZero() {
			row.StaleSince = ptr.StaleSince.UTC().Format(time.RFC3339)
		}
		row.LastOutcome = ptr.LastOutcome
		row.UnparsedLines = ptr.UnparsedLines
		row.FirstBadLine = ptr.FirstBadLine
	}

	if st, ok := o.lastStatus[g.Name]; ok {
		if st.lastOutcome != "" {
			row.LastOutcome = st.lastOutcome
		}
		if row.StaleSince == "" && !st.staleSince.IsZero() {
			row.StaleSince = st.staleSince.UTC().Format(time.RFC3339)
		}
		if st.unparsedLines > 0 {
			row.UnparsedLines = st.unparsedLines
			row.FirstBadLine = st.firstBadLine
		}
	}

	if o.sched.isPaused(g.Name) {
		row.NextAttempt = "paused"
	} else if g.Source.Kind == sourceKindCountry {
		if next := o.sched.nextAttemptForCountry(); !next.IsZero() {
			row.NextAttempt = next.UTC().Format(time.RFC3339)
		}
	} else if next := o.sched.nextAttemptForGroup(g.Name); !next.IsZero() {
		row.NextAttempt = next.UTC().Format(time.RFC3339)
	}

	if g.Source.Kind == sourceKindCountry {
		row.Registries = o.rir.showRows(o.cfg.rirSources)
	}

	if g.Source.Kind == sourceKindDNS {
		entries := o.dns.entriesFor(g)
		nameRows := make([]showDNSNameRow, 0, len(g.DNSNames))
		for _, dnsName := range g.DNSNames {
			famRows := make([]showDNSFamilyRow, 0, len(dnsFamilies))
			for _, fam := range dnsFamilies {
				entry, recorded := entries[dnsNameKey{group: g.Name, name: dnsName, family: fam}]
				if !recorded {
					famRows = append(famRows, showDNSFamilyRow{
						Family:    fam.label,
						Status:    "missing",
						Addresses: []string{},
					})
					continue
				}
				fr := showDNSFamilyRow{
					Family:    fam.label,
					Status:    entry.Status,
					Count:     len(entry.Addresses),
					Addresses: nonNilStrings(slices.Clone(entry.Addresses)),
				}
				if !entry.ResolvedAt.IsZero() {
					fr.LastResolved = entry.ResolvedAt.UTC().Format(time.RFC3339)
				}
				if entry.failing() {
					fr.FailingSince = entry.FailingSince.UTC().Format(time.RFC3339)
				}
				famRows = append(famRows, fr)
			}
			nameRows = append(nameRows, showDNSNameRow{
				Name:     dnsName,
				Families: famRows,
			})
		}
		row.Members.Names = nameRows
	}

	if recs, err := o.history.records(ctx, g.Name, defaultHistoryShowLimit); err == nil && len(recs) > 0 {
		row.History = recs
	}
	return row
}

// unknownGroupError refuses an unknown or non-sourced group name, listing all
// configured sourced groups in the explanation and fix (AC-24).
func unknownGroupError(cfg ownerConfig, wanted string) error {
	names := cfg.groupNames()
	var why, fix textbuf.Buffer
	if len(names) == 0 {
		why.Str("No URL-, DNS-, or country-sourced policy address groups are configured.")
		fix.Str("configure a policy address-group with url, dns, or country first")
	} else {
		slices.Sort(names)
		joined := textbuf.Join(names, ", ")
		why.Str("Configured sourced policy address groups: ").Str(joined).Byte('.')
		fix.Str("show policy address-group ").Str(names[0])
	}
	var prob textbuf.Buffer
	prob.Str("policy address-group: no sourced group named ").Str(wanted)
	return opererr.New(prob.String(), why.String(), fix.String())
}

// limitGroupNameFromPipe extracts one `| limit name <group>` filter from pipe.
func limitGroupNameFromPipe(pipe []sdk.PipeOperation) (string, error) {
	var wanted string
	for _, op := range pipe {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			return "", opererr.New(
				"show policy address-group: unsupported pipe operation "+op.Name,
				"Only limit name is supported on show policy address-group.",
				fixShowAddressGroupPipe,
			)
		}
		if len(op.Args) != 2 {
			return "", opererr.New(
				"show policy address-group: limit requires key and value",
				"Provide limit name followed by a configured sourced policy address group name.",
				fixShowAddressGroupPipe,
			)
		}
		if !strings.EqualFold(op.Args[0], leafName) {
			return "", opererr.New(
				"show policy address-group: unknown limit key "+op.Args[0],
				"Valid limit keys for show policy address-group: name.",
				fixShowAddressGroupPipe,
			)
		}
		if wanted != "" {
			return "", opererr.New(
				"show policy address-group: multiple limit name filters are not supported",
				"show policy address-group narrows to one sourced group name at a time.",
				fixShowAddressGroupPipe,
			)
		}
		wanted = op.Args[1]
	}
	return wanted, nil
}
