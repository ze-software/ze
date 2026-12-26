// Design: docs/architecture/resolve.md -- RIR delegation lookup and refresh
// Related: register_rir.go -- the two wire methods these handlers answer
// Related: resolve.go -- the resolve component's other RPC handlers
//
// Two commands read and write one table. `show resolve rir <asn>` answers
// which Regional Internet Registry holds an AS number, and `update resolve
// rir` refreshes the table from the five registry delegation files configured
// under system rir delegation-source into the managed zefs store.

package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/zefs"
)

// delegationFetch is how the refresh reads one registry delegation file. It is
// a variable so a test answers from its own fixtures rather than reaching the
// network; production leaves it nil, and handleRIRRefresh dials each registry
// from its configured source-address.
var delegationFetch irr.DelegationFetch

// readDelegationEntries reads the configured delegation-source entries for
// handleRIRRefresh. Tests may override it to supply entries without a store.
var readDelegationEntries = configuredDelegationEntries

// handleRIRASN answers which registry holds one AS number. An AS number in no
// delegated range and a table that could not be read are two different
// answers, and this handler keeps them apart (ai/rules/principles.md).
func handleRIRASN(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	asn, errResp := requireASN(args)
	if errResp != nil {
		return errResp, nil
	}

	entry, err := irr.RegistryForASN(asn)
	if errors.Is(err, irr.ErrASNUnallocated) {
		var tb textbuf.Buffer
		return errResponse(tb.Str("AS").Uint32(asn).Str(" is in no delegated range").String())
	}
	if err != nil {
		var tb textbuf.Buffer
		return errResponse(tb.Str("RIR delegation table unreadable: ").Err(err).String())
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldASN:      asn,
			"registry":    entry.RIR,
			"whois":       entry.Whois,
			"range-start": entry.Start,
			"range-end":   entry.End,
		},
	}, nil
}

// handleRIRRefresh fetches the five registry delegation files configured under
// system rir delegation-source and stores the table under meta/rir/delegation.
// Every registry MUST configure a valid url and usable source-address: an
// omitted registry or a local file entry stops the refresh before any request
// is sent, leaving the stored table untouched.
func handleRIRRefresh(cc *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	if len(args) != 0 {
		return errResponse("update resolve rir: unexpected arguments")
	}

	entries, err := readDelegationEntries(cc)
	if err != nil {
		var tb textbuf.Buffer
		return errResponse(tb.Str("update resolve rir: ").Err(err).String())
	}

	urls, sourceAddrs, refusal := validateRIRRefreshEntries(entries)
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}

	var fetch irr.DelegationRegistryFetch
	if delegationFetch != nil {
		fetch = func(ctx context.Context, _ string, delegationURL string) (io.ReadCloser, error) {
			return delegationFetch(ctx, delegationURL)
		}
	} else {
		fetchers := make(map[string]irr.DelegationFetch, len(sourceAddrs))
		for reg, src := range sourceAddrs {
			f, fetchErr := irr.HTTPDelegationFetchForSource(src)
			if fetchErr != nil {
				var tb textbuf.Buffer
				return errResponse(tb.Str("update resolve rir: ").Str(reg).Str(" source-address: ").Err(fetchErr).String())
			}
			fetchers[reg] = f
		}
		fetch = func(ctx context.Context, registry, delegationURL string) (io.ReadCloser, error) {
			return fetchers[registry](ctx, delegationURL)
		}
	}

	table, _, err := irr.FetchDelegationTableForRegistries(refreshContext(cc), urls, fetch)
	if err != nil {
		var tb textbuf.Buffer
		return errResponse(tb.Str("update resolve rir: ").Err(err).String())
	}

	blob, err := irr.RenderDelegationTable(table)
	if err != nil {
		var tb textbuf.Buffer
		return errResponse(tb.Str("update resolve rir: ").Err(err).String())
	}

	stored, err := statestore.Put(zefs.KeyRIRDelegation.Pattern, blob)
	if err != nil {
		var tb textbuf.Buffer
		return errResponse(tb.Str("update resolve rir: the delegation table was not stored: ").Err(err).String())
	}
	if !stored {
		return errResponse("update resolve rir: the delegation table was not stored, because no state store is registered")
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"key":       zefs.KeyRIRDelegation.Pattern,
			"ranges":    len(table.Ranges),
			"generated": table.Generated.Format(time.DateOnly),
		},
	}, nil
}

// validateRIRRefreshEntries checks that all five RIR registries have a valid
// fetch URL and usable outbound source-address for `update resolve rir`.
// A registry configured with `file` is refused naming that registry and its
// filename without printing any `set ... url` line for it (AC-10).
func validateRIRRefreshEntries(entries map[string]system.RIRDelegationEntry) (map[string]string, map[string]network.SourceAddress, *opererr.Error) {
	tokens := irr.RegistryTokens()

	// Check for local file entries first: `update resolve rir` downloads over
	// HTTP(S) and never reads a local file, and MUST NOT print a `set ... url`
	// line for a registry that already names a local file.
	var fileRegs []string
	var fileDesc []string
	for _, reg := range tokens {
		entry := entries[reg]
		if entry.File != "" {
			fileRegs = append(fileRegs, reg)
			fileDesc = append(fileDesc, reg+" ("+entry.File+")")
		}
	}
	if len(fileRegs) > 0 {
		var what, fix textbuf.Buffer
		what.Str("update resolve rir: ").Str(strings.Join(fileDesc, ", "))
		if len(fileRegs) == 1 {
			what.Str(" uses a local file")
			fix.Str("keep the file, which the country groups read, and the stored table stays in use; or replace file by url and source-address in system rir delegation-source ").Str(fileRegs[0])
		} else {
			what.Str(" use local files")
			fix.Str("keep the files, which the country groups read, and the stored table stays in use; or replace file by url and source-address in each entry")
		}
		return nil, nil, opererr.New(
			what.String(),
			"this command downloads and does not read a local file",
			fix.String(),
		)
	}

	// Validate configured URLs against ValidateFetchURL before collecting
	// missing url/source-address entries so off-box plain HTTP is refused
	// with its exact fetch-rule message.
	for _, reg := range tokens {
		entry := entries[reg]
		if entry.URL == "" {
			continue
		}
		if err := config.ValidateFetchURL(entry.URL); err != nil {
			var what, fix textbuf.Buffer
			what.Str("update resolve rir: the ").Str(reg).Str(" delegation source is refused: ").Err(err)
			fix.Str("set system rir delegation-source ").Str(reg).Str(" url ").Str(irr.SuggestedRIRDelegationURL(reg))
			return nil, nil, opererr.New(
				what.String(),
				"Delegation source URLs require https:// (or http:// on loopback)",
				fix.String(),
			)
		}
	}

	urls := make(map[string]string, len(tokens))
	sources := make(map[string]network.SourceAddress, len(tokens))
	var missingRegs []string
	var fixLines []string

	for _, reg := range tokens {
		entry := entries[reg]
		if entry.URL == "" {
			missingRegs = append(missingRegs, reg)
			fixLines = append(fixLines,
				"set system rir delegation-source "+reg+" url "+irr.SuggestedRIRDelegationURL(reg),
			)
			if entry.SourceAddress == "" || parseUsableRIRSource(entry.SourceAddress, "") != nil {
				fixLines = append(fixLines,
					"set system rir delegation-source "+reg+" source-address auto",
				)
			}
			continue
		}
		src, srcErr := parseUsableRIRSourceAddr(entry.SourceAddress, entry.URL)
		if srcErr != nil {
			missingRegs = append(missingRegs, reg)
			fixLines = append(fixLines,
				"set system rir delegation-source "+reg+" source-address auto",
			)
			continue
		}
		urls[reg] = entry.URL
		sources[reg] = src
	}

	if len(missingRegs) > 0 {
		var what textbuf.Buffer
		what.Str("update resolve rir: delegation-source is not fully configured for ").Str(strings.Join(missingRegs, ", "))
		return nil, nil, opererr.New(
			what.String(),
			"Ze contacts no registry that the configuration does not name",
			strings.Join(fixLines, "\n     "),
		)
	}
	return urls, sources, nil
}

func parseUsableRIRSource(rawSource, rawURL string) error {
	_, err := parseUsableRIRSourceAddr(rawSource, rawURL)
	return err
}

func parseUsableRIRSourceAddr(rawSource, rawURL string) (network.SourceAddress, error) {
	if strings.TrimSpace(rawSource) == "" {
		return network.SourceAddress{}, errors.New("source-address is not set")
	}
	src, err := network.ParseSourceAddress(rawSource)
	if err != nil {
		return network.SourceAddress{}, err
	}
	if src.IsListener() {
		return network.SourceAddress{}, errors.New("source-address listener is not supported")
	}
	if rawURL != "" {
		if parsed, parseErr := url.Parse(rawURL); parseErr == nil {
			if famErr := network.CheckSourceFamily(src, parsed.Hostname()); famErr != nil {
				return network.SourceAddress{}, famErr
			}
		}
	}
	return src, nil
}

// configuredDelegationEntries answers the active delegation-source entries
// committed under system rir, keyed by registry token, read from the config
// tree as it stands NOW.
func configuredDelegationEntries(cc *plugindispatch.CommandContext) (map[string]system.RIRDelegationEntry, error) {
	none := map[string]system.RIRDelegationEntry{}

	if cc == nil || cc.Server == nil {
		return none, nil
	}

	configPath := cc.Server.ConfigPath()
	if configPath == "" {
		return none, nil
	}

	store := statestore.Store()
	if store == nil {
		return nil, fmt.Errorf("read the config at %s: %w; run ze init", configPath, storage.ErrNoStore)
	}
	data, err := storage.ReadActiveConfig(store, configPath)
	if err != nil {
		return nil, fmt.Errorf("read the config at %s: %w", configPath, err)
	}
	ed, err := cli.NewEditorFromContent(data, configPath)
	if err != nil {
		return nil, fmt.Errorf("parse the config at %s: %w", configPath, err)
	}
	defer func() { _ = ed.Close() }()

	return system.ExtractSystemConfig(ed.Tree()).RIRDelegationEntries, nil
}

// configuredDelegationSources answers the configured delegation-source URLs
// keyed by registry token, retained for tests that check config-to-reader wiring.
func configuredDelegationSources(cc *plugindispatch.CommandContext) (map[string]string, error) {
	entries, err := readDelegationEntries(cc)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(entries))
	for reg, e := range entries {
		if e.URL != "" {
			out[reg] = e.URL
		}
	}
	return out, nil
}

// refreshContext answers the context the fetch runs under. A command arriving
// over the trusted transport carries its own, and a direct call carries none:
// the per-file timeout in the irr package bounds the run either way.
func refreshContext(cc *plugindispatch.CommandContext) context.Context {
	if cc != nil && cc.RequestContext != nil {
		return cc.RequestContext
	}
	return context.Background()
}
