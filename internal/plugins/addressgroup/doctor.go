// Design: docs/architecture/address-group-owner.md -- doctor checks and diagnostic codes
// Related: register.go -- registers all codes, event codes, and the post-config check
// Related: owner.go -- answers the Stage 1 runtime check via OnDoctorCheck

package addressgroup

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	exampleDoctorJSON = "ze doctor '|' json"

	// codeDoctorServiceNotStarted matches the code cmd/ze/hub/doctor_codes.go
	// registers for services and entries kept unstarted because a required
	// setting such as source-address is missing or unusable.
	codeDoctorServiceNotStarted = "doctor-service-not-started"

	codeAddressGroupStale       = "doctor-address-group-stale"
	codeAddressGroupNoData      = "doctor-address-group-no-data"
	codeAddressGroupUnreadable  = "doctor-address-group-unreadable"
	codeAddressGroupUnsaved     = "doctor-address-group-unsaved"
	codeAddressGroupChangeLog   = "doctor-address-group-change-log"
	codeAddressGroupFetchFailed = "doctor-address-group-fetch-failed"
	codeAddressGroupOversize    = "doctor-address-group-oversize"

	runtimeCheckName    = "address-group-runtime"
	postConfigCheckName = "address-group-data"

	staleAfter = 24 * time.Hour
)

// runtimeDoctorCheckDecl is declared at Stage 1 so `show doctor` queries the
// live owner process whether it runs internal or forked.
var runtimeDoctorCheckDecl = sdk.DoctorCheckDecl{
	Name:  runtimeCheckName,
	Phase: sdk.DoctorPhaseRuntime,
	Codes: []string{
		codeAddressGroupUnreadable,
		codeAddressGroupUnsaved,
		codeAddressGroupChangeLog,
		codeAddressGroupFetchFailed,
		codeAddressGroupOversize,
	},
}

// addressGroupDiagnosticCodes holds explanation metadata for every code this
// plugin owns, served by `ze show diagnostic <code>`.
var addressGroupDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeAddressGroupStale,
		Title: "Sourced policy address group is enforcing stale members",
		Description: "A URL-, DNS-, or country-sourced policy address group has been failing to refresh for more than 24 hours. " +
			"Ze keeps enforcing the last good stored dataset rather than emptying active rules. Check upstream reachability " +
			"and run 'update policy address-group <name>'. When a group should no longer be enforced, run " +
			"'clear policy address-group <name>'.",
		Examples: []string{exampleDoctorJSON, cmdShowAddressGroup, "ze show diagnostic " + codeAddressGroupStale},
	},
	{
		Code:  codeAddressGroupNoData,
		Title: "Sourced policy address group has no stored members",
		Description: "A configured URL-, DNS-, or country-sourced policy address group has no stored dataset for its current source. " +
			"Any firewall table naming it is held back until a valid dataset is stored. Run 'update policy address-group <name>' " +
			"to fetch or resolve it now.",
		Examples: []string{exampleDoctorJSON, cmdShowAddressGroup, "ze show diagnostic " + codeAddressGroupNoData},
	},
	{
		Code:  codeAddressGroupUnreadable,
		Title: "Sourced policy address group has an unreadable stored value",
		Description: "A stored dataset, pointer, DNS answer, or RIR manifest/chunk for a sourced policy address group could not be read, decoded, " +
			"or verified against its SHA-256 digest. Ze treats it as absent and re-fetches at once while consumers retain " +
			"their previously enforced copy. Run 'update policy address-group <name>' to rewrite the stored dataset.",
		Examples: []string{exampleDoctorJSON, cmdShowAddressGroup, "ze show diagnostic " + codeAddressGroupUnreadable},
	},
	{
		Code:  codeAddressGroupUnsaved,
		Title: "Sourced policy address group update could not be saved",
		Description: "A fetched dataset, pointer, generation increment, DNS answer, or RIR manifest/chunk could not be written to the daemon " +
			"state store, or consumers could not be notified. Ze keeps memory and the store equal so the previous copy stays " +
			"enforced. Check disk space and store permissions, then run 'update policy address-group <name>'.",
		Examples: []string{exampleDoctorJSON, cmdShowAddressGroup, "ze show diagnostic " + codeAddressGroupUnsaved},
	},
	{
		Code:  codeAddressGroupChangeLog,
		Title: "Sourced policy address group change history is unavailable",
		Description: "Ze could not read or write the bounded membership change history under meta/address-group/history/{group}. " +
			"Dataset publication continues normally, but history entries may be incomplete. Check state store health and disk space, " +
			"then run 'update policy address-group <name>'.",
		Examples: []string{exampleDoctorJSON, changeLogFix, "ze show warnings"},
	},
	{
		Code:  codeAddressGroupFetchFailed,
		Title: "Sourced policy address group refresh failed",
		Description: "Fetching a URL list, resolving a DNS name, or fetching/parsing an RIR statistics file failed (transport error, TLS error, unexpected HTTP status, " +
			"redirect, checksum mismatch, parse error, truncated body, empty list, or resolver error). Ze retains the last good dataset and retries with " +
			"exponential backoff up to the refresh interval. Inspect 'show policy address-group <name>' and fix the upstream source.",
		Examples: []string{exampleDoctorJSON, cmdShowAddressGroup, "ze show diagnostic " + codeAddressGroupFetchFailed},
	},
	{
		Code:  codeAddressGroupOversize,
		Title: "Sourced policy address group exceeds the per-family member bound",
		Description: "A downloaded address list exceeded 500,000 raw prefixes in IPv4 or IPv6 (or exceeded the 12,000,000-byte " +
			"dataset storage bound). Ze refuses the list whole rather than truncating it, and keeps enforcing the previous stored " +
			"dataset. Narrow the upstream list or split it across multiple address groups.",
		Examples: []string{exampleDoctorJSON, cmdShowAddressGroup, "ze show diagnostic " + codeAddressGroupOversize},
	},
}

// runtimeProblem records one live failure observed by the owner worker.
type runtimeProblem struct {
	code  string
	since time.Time
	err   error
	fix   string
}

// checkAddressGroupData is the post-config doctor check reading the saved
// config tree and the read-only state store.
func checkAddressGroupData(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards registerAddressGroupDoctor -- non-Tree context has no config to check
	if !ok {
		return nil
	}
	if tree == nil {
		return nil
	}
	cfg, err := extractSourcedGroupsFromTree(config.ActiveConfigMap(tree.ToMap()))
	// refuse-by-default: guards registerAddressGroupDoctor -- invalid config tree is reported by config validation
	if err != nil {
		return nil
	}
	if len(cfg.groups) == 0 {
		return nil
	}

	dir := ctx.ConfigDir
	if dir == "" {
		dir = resolve.StoreDir("")
	}
	persistence, err := storage.OpenReadOnly(dir, dir)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("address-group state store could not be opened: ").Err(err)
		return []diagnostic.Diagnostic{{
			Code:     codeAddressGroupUnreadable,
			Severity: diagnostic.SeverityWarning,
			Message:  tb.String(),
			Help:     "verify state store permissions and run 'ze doctor'",
			Fix:      cmdShowAddressGroup,
		}}
	}
	defer func() { _ = persistence.Close() }()

	reader := storageStateReader{store: persistence}
	return evaluateStoredGroupDiagnostics(context.Background(), cfg, reader, time.Now())
}

type storageStateReader struct {
	store storage.Storage
}

func (r storageStateReader) StateGet(_ context.Context, key string) ([]byte, bool, error) {
	data, err := r.store.ReadKey(key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return data, true, nil
}

// evaluateStoredGroupDiagnostics judges stored pointers/datasets against cfg.
func evaluateStoredGroupDiagnostics(ctx context.Context, cfg ownerConfig, reader policygroup.StateReader, now time.Time) []diagnostic.Diagnostic {
	var diags []diagnostic.Diagnostic
	for i := range cfg.groups {
		g := &cfg.groups[i]
		if g.Source.Kind == sourceKindURL && g.SourceErr != nil {
			fix := urlSourceFix(g.Name)
			diags = append(diags, diagnostic.Diagnostic{
				Code:     codeDoctorServiceNotStarted,
				Severity: diagnostic.SeverityWarning,
				Message:  g.SourceErr.Error(),
				Help:     "set a concrete IP address or auto on this URL address group",
				Fix:      fix,
			})
			continue
		}
		stored, err := policygroup.ReadGroupMode(ctx, reader, g.Name, g.Source, policygroup.MatchModeStart)
		fix := updateFix(g.Name)
		help := updateHelp(g.Name)
		if g.Source.Kind == sourceKindCountry && cfg.hasMissingRIRSources() {
			fix = missingRegistriesFix(cfg.rirSources)
			help = "configure system rir delegation-source for every missing registry"
		}
		if errors.Is(err, policygroup.ErrNotStored) {
			var tb textbuf.Buffer
			tb.Str("policy address-group ").Str(g.Name).Str(" has no stored members for its configured ").Str(g.Source.Kind).Str(" source")
			diags = append(diags, diagnostic.Diagnostic{
				Code:     codeAddressGroupNoData,
				Severity: diagnostic.SeverityWarning,
				Message:  tb.String(),
				Help:     help,
				Fix:      fix,
			})
			continue
		}
		if err != nil {
			var tb textbuf.Buffer
			tb.Str("policy address-group ").Str(g.Name).Str(" has an unreadable stored dataset: ").Err(err)
			diags = append(diags, diagnostic.Diagnostic{
				Code:     codeAddressGroupUnreadable,
				Severity: diagnostic.SeverityWarning,
				Message:  tb.String(),
				Help:     help,
				Fix:      fix,
			})
			continue
		}
		staleSince := stored.Pointer.StaleSince
		if staleSince.IsZero() {
			staleSince = stored.Dataset.StaleSince()
		}
		pointerStaleReported := false
		if !staleSince.IsZero() && now.Sub(staleSince) > staleAfter {
			var tb textbuf.Buffer
			tb.Str("policy address-group ").Str(g.Name).Str(" has been failing to refresh since ")
			tb.Str(staleSince.UTC().Format(time.RFC3339)).Str(" and is enforcing stale members")
			diags = append(diags, diagnostic.Diagnostic{
				Code:     codeAddressGroupStale,
				Severity: diagnostic.SeverityWarning,
				Message:  tb.String(),
				Actual:   int(now.Sub(staleSince).Seconds()),
				Help:     help,
				Fix:      fix,
			})
			pointerStaleReported = true
		}
		if g.Source.Kind == sourceKindDNS {
			diags = append(diags, evaluateStoredDNSDiagnostics(ctx, *g, reader, now, pointerStaleReported)...)
		}
	}
	if cfg.hasCountryGroups() {
		diags = append(diags, evaluateStoredRIRDiagnostics(ctx, cfg, reader)...)
	}
	return diags
}

func evaluateStoredRIRDiagnostics(ctx context.Context, cfg ownerConfig, reader policygroup.StateReader) []diagnostic.Diagnostic {
	var diags []diagnostic.Diagnostic
	firstGroup := cfg.firstCountryGroupName()
	fix := updateFix(firstGroup)
	help := updateHelp(firstGroup)
	missingRIR := cfg.hasMissingRIRSources()
	if missingRIR {
		fix = missingRegistriesFix(cfg.rirSources)
		help = "configure system rir delegation-source for every missing registry"
	}
	for _, reg := range irr.RegistryTokens() {
		spec := cfg.rirSources[reg]
		key := zefs.KeyAddressGroupRIRManifest.Key(reg)
		raw, found, err := reader.StateGet(ctx, key)
		if err != nil {
			var tb textbuf.Buffer
			tb.Str("address-group RIR ").Str(reg).Str(" manifest could not be read: ").Err(err)
			diags = append(diags, diagnostic.Diagnostic{
				Code:     codeAddressGroupUnreadable,
				Severity: diagnostic.SeverityWarning,
				Message:  tb.String(),
				Help:     help,
				Fix:      fix,
			})
			continue
		}
		if !found {
			if !spec.usable() {
				continue
			}
			var tb textbuf.Buffer
			tb.Str("address-group RIR ").Str(reg).Str(" (").Str(spec.redactedLocation()).Str(") has no stored delegation file")
			diags = append(diags, diagnostic.Diagnostic{
				Code:     codeAddressGroupNoData,
				Severity: diagnostic.SeverityWarning,
				Message:  tb.String(),
				Help:     help,
				Fix:      fix,
			})
			continue
		}
		if _, decErr := decodeRIRManifest(reg, raw); decErr != nil {
			var tb textbuf.Buffer
			tb.Str("address-group RIR ").Str(reg).Str(" manifest is unreadable: ").Err(decErr)
			diags = append(diags, diagnostic.Diagnostic{
				Code:     codeAddressGroupUnreadable,
				Severity: diagnostic.SeverityWarning,
				Message:  tb.String(),
				Help:     help,
				Fix:      fix,
			})
		}
	}
	return diags
}

func evaluateStoredDNSDiagnostics(
	ctx context.Context,
	g groupConfig,
	reader policygroup.StateReader,
	now time.Time,
	pointerStaleReported bool,
) []diagnostic.Diagnostic {
	var diags []diagnostic.Diagnostic
	for _, name := range g.DNSNames {
		for _, fam := range dnsFamilies {
			key := policygroup.DNSAnswerKey(g.Name, name, fam.label)
			raw, found, readErr := reader.StateGet(ctx, key)
			if readErr != nil {
				var tb textbuf.Buffer
				tb.Str("policy address-group ").Str(g.Name).Str(" has an unreadable stored DNS answer for ")
				tb.Str(name).Byte(' ').Str(fam.label).Str(": ").Err(readErr)
				diags = append(diags, diagnostic.Diagnostic{
					Code:     codeAddressGroupUnreadable,
					Severity: diagnostic.SeverityWarning,
					Message:  tb.String(),
					Help:     updateHelp(g.Name),
					Fix:      updateFix(g.Name),
				})
				continue
			}
			if !found {
				continue
			}
			entry, decErr := decodeSavedAnswer(raw, fam)
			if decErr != nil {
				var tb textbuf.Buffer
				tb.Str("policy address-group ").Str(g.Name).Str(" has an unreadable stored DNS answer for ")
				tb.Str(name).Byte(' ').Str(fam.label).Str(": ").Err(decErr)
				diags = append(diags, diagnostic.Diagnostic{
					Code:     codeAddressGroupUnreadable,
					Severity: diagnostic.SeverityWarning,
					Message:  tb.String(),
					Help:     updateHelp(g.Name),
					Fix:      updateFix(g.Name),
				})
				continue
			}
			if pointerStaleReported {
				continue
			}
			if !entry.failing() {
				continue
			}
			if now.Sub(entry.FailingSince) <= staleAfter {
				continue
			}
			var tb textbuf.Buffer
			tb.Str("policy address-group ").Str(g.Name).Str(" DNS name ").Str(name).Byte(' ').Str(fam.label)
			tb.Str(" has been failing to resolve since ").Str(entry.FailingSince.UTC().Format(time.RFC3339))
			tb.Str(" and is enforcing stale members")
			diags = append(diags, diagnostic.Diagnostic{
				Code:     codeAddressGroupStale,
				Severity: diagnostic.SeverityWarning,
				Message:  tb.String(),
				Actual:   int(now.Sub(entry.FailingSince).Seconds()),
				Help:     updateHelp(g.Name),
				Fix:      updateFix(g.Name),
			})
		}
	}
	return diags
}

// answerDoctorCheck answers the Stage 1 runtime check from the live worker view.
func (o *owner) answerDoctorCheck(name string) ([]sdk.DoctorCheckDiagnostic, error) {
	if name != runtimeCheckName {
		var tb textbuf.Buffer
		return nil, errors.New(tb.Str("address-group: unknown doctor check ").Str(name).String())
	}
	o.mu.Lock()
	published := o.view.published
	findings := slices.Clone(o.view.findings)
	o.mu.Unlock()
	if !published {
		return nil, errNotLoaded()
	}
	return findings, nil
}

func errNotLoaded() error {
	return opererr.New(
		"the address-group plugin has not read its stored datasets yet",
		"It answers from what it read from the store, and its first read runs once startup completes.",
		cmdShowAddressGroup,
	)
}

func (o *owner) buildRuntimeFindings() []sdk.DoctorCheckDiagnostic {
	var out []sdk.DoctorCheckDiagnostic

	subjects := make([]string, 0, len(o.problems))
	for subject := range o.problems {
		subjects = append(subjects, subject)
	}
	slices.Sort(subjects)
	for _, subject := range subjects {
		prob := o.problems[subject]
		var tb textbuf.Buffer
		tb.Str("address-group: ").Str(subject).Str(" (").Err(prob.err).Str(") since ")
		tb.Str(prob.since.UTC().Format(time.RFC3339))
		fix := prob.fix
		if fix == "" {
			fix = o.fixForGroupName(subject)
		} else if o.cfg.hasMissingRIRSources() {
			if g, ok := o.cfg.groupByName(subject); ok && g.Source.Kind == sourceKindCountry && strings.HasPrefix(fix, "update policy address-group") {
				fix = missingRegistriesFix(o.cfg.rirSources)
			}
		}
		out = append(out, sdk.DoctorCheckDiagnostic{
			Code:     prob.code,
			Severity: string(diagnostic.SeverityWarning),
			Message:  tb.String(),
			Fix:      fix,
		})
	}

	for _, unit := range o.dns.unsavedFor() {
		out = append(out, sdk.DoctorCheckDiagnostic{
			Code:     codeAddressGroupUnsaved,
			Severity: string(diagnostic.SeverityWarning),
			Message:  unsavedDNSMessage(unit),
			Fix:      updateFix(unit.key.group),
		})
	}

	for i := range o.cfg.groups {
		g := &o.cfg.groups[i]
		if g.Source.Kind != sourceKindDNS {
			continue
		}
		for _, unit := range o.dns.unreadableFor(g.Name) {
			var tb textbuf.Buffer
			tb.Str("policy address-group ").Str(unit.group).Str(" has an unreadable stored DNS answer for ")
			tb.Str(unit.name).Byte(' ').Str(unit.family.label)
			out = append(out, sdk.DoctorCheckDiagnostic{
				Code:     codeAddressGroupUnreadable,
				Severity: string(diagnostic.SeverityWarning),
				Message:  tb.String(),
				Fix:      updateFix(unit.group),
			})
		}
	}

	out = append(out, o.rir.findings(o.cfg, o.clock())...)

	if histFails := o.history.failures(); len(histFails) > 0 {
		groups := make([]string, 0, len(histFails))
		for g := range histFails {
			groups = append(groups, g)
		}
		slices.Sort(groups)
		for _, g := range groups {
			out = append(out, sdk.DoctorCheckDiagnostic{
				Code:     codeAddressGroupChangeLog,
				Severity: string(diagnostic.SeverityWarning),
				Message:  histFails[g],
				Fix:      changeLogFix,
			})
		}
	}

	slices.SortFunc(out, func(a, b sdk.DoctorCheckDiagnostic) int {
		if c := strings.Compare(a.Code, b.Code); c != 0 {
			return c
		}
		return strings.Compare(a.Message, b.Message)
	})
	return out
}

func unsavedDNSMessage(unit unsavedUnit) string {
	var tb textbuf.Buffer
	tb.Str("policy address-group ").Str(unit.key.group).Str(" could not save the DNS answer for ")
	tb.Str(unit.key.name).Byte(' ').Str(unit.key.family.label).Str(" at ")
	tb.Str(unit.failure.at.UTC().Format(time.RFC3339)).Str(" (").Err(unit.failure.err)
	tb.Str("), so the previous answer stays stored")
	return tb.String()
}

func updateHelp(groupName string) string {
	var tb textbuf.Buffer
	return tb.Str("run 'update policy address-group ").Str(groupName).Byte('\'').String()
}

func updateFix(groupName string) string {
	var tb textbuf.Buffer
	return tb.Str("update policy address-group ").Str(groupName).String()
}

func clearFix(groupName string) string {
	var tb textbuf.Buffer
	return tb.Str("clear policy address-group ").Str(groupName).String()
}
