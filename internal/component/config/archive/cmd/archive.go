// Design: docs/architecture/api/commands.md -- config archive trigger handler

package cmd

import (
	"errors"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/command"
	iconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/archive"
	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	stdinConfigPath       = "-"
	defaultValidateTarget = "ze.conf"
	msgArchivedPrefix     = "archived "

	// archiveNameLeaf is the leaf of request config archive that names the
	// archive block (ze-config-archive-cmd.yang).
	archiveNameLeaf = "name"
)

// GenerationSnapshot describes the daemon's active archive generation for one
// manual archive request. When Excluded is non-empty, startup excluded one or
// more invalid archive blocks and Prepared and Tree hold the immutable,
// accepted post-evolution running configuration snapshot; otherwise ReadLive
// reads the startup-selected configuration authority (explicit file or active
// stored version).
//
// Prepared and Excluded are read-only slices owned by the active generation.
// Callers MUST invoke Release when non-nil once the manual archive finishes so
// hub shutdown and reload replacement drain in-flight manual readers before
// releasing or replacing the borrowed store.
type GenerationSnapshot struct {
	ConfigPath string
	Prepared   []byte
	Tree       *iconfig.Tree
	Excluded   []archive.InvalidArchiveEntry
	ReadLive   func() ([]byte, *iconfig.Tree, error)
	Release    func()
}

type generationState uint8

const (
	generationUnregistered generationState = iota
	generationAvailable
	generationUnavailable
)

var (
	generationProviderMu sync.RWMutex
	generationProvider   func() (GenerationSnapshot, bool)
)

// SetGenerationProvider installs or clears the daemon's active archive
// generation provider for manual `ze config archive <name>` requests.
// Safe for concurrent use.
func SetGenerationProvider(fn func() (GenerationSnapshot, bool)) {
	generationProviderMu.Lock()
	generationProvider = fn
	generationProviderMu.Unlock()
}

func acquireGeneration() (GenerationSnapshot, generationState) {
	generationProviderMu.RLock()
	fn := generationProvider
	generationProviderMu.RUnlock()
	if fn == nil {
		return GenerationSnapshot{}, generationUnregistered
	}
	snap, ok := fn()
	if !ok {
		return GenerationSnapshot{}, generationUnavailable
	}
	return snap, generationAvailable
}

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-config:archive-trigger",
			Handler:    handleArchiveTrigger,
		},
	)
}

func handleArchiveTrigger(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	archiveName, found := validated.Value(archiveNameLeaf)
	if !found {
		return plugin.OperatorErrorResponse(opererr.New(
			"config archive requires an archive block name",
			"each archive destination is selected by its configured name under system archive",
			"ze config archive <name>",
		)), nil
	}

	if ctx == nil {
		return plugin.OperatorErrorResponse(serverUnavailableError(archiveName)), nil
	}
	if ctx.Server == nil {
		return plugin.OperatorErrorResponse(serverUnavailableError(archiveName)), nil
	}

	snap, state := acquireGeneration()
	switch state {
	case generationAvailable:
		if snap.Release != nil {
			defer snap.Release()
		}
	case generationUnavailable:
		return plugin.OperatorErrorResponse(opererr.New(
			"config archive is unavailable while the daemon is reloading or shutting down",
			"the active archive generation is closed, so Ze will not read an uncoordinated file from disk",
			"ze config archive "+archiveName,
		)), nil
	case generationUnregistered:
		fallback, fallbackErr := standaloneGenerationSnapshot(ctx.Server.ConfigPath())
		if fallbackErr != nil {
			return plugin.OperatorErrorResponse(fallbackErr), nil
		}
		snap = fallback
	default:
		panic("BUG: archive cmd: unknown generation state")
	}

	eventFn := func(_, _ string, content []byte) {
		ctx.Server.EmitEngineEventContext(ctx.Context(), "config", "archive", content) //nolint:errcheck // best-effort event
	}

	if len(snap.Excluded) > 0 {
		return triggerExcludedGeneration(archiveName, &snap, eventFn), nil
	}
	return triggerLiveGeneration(archiveName, &snap, eventFn), nil
}

func triggerExcludedGeneration(archiveName string, snap *GenerationSnapshot, eventFn archive.EventEmitter) *plugin.Response {
	if excl, found := findInvalidEntry(snap.Excluded, archiveName); found {
		return plugin.OperatorErrorResponse(archiveOperatorError(
			excl.Cause,
			"archive block "+archiveName+" was excluded at startup",
			"this archive block failed validation when Ze started and is not active",
			"ze config validate "+validateTarget(snap.ConfigPath),
		))
	}
	if snap.Tree == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			"accepted running configuration snapshot is unavailable for archive "+archiveName,
			"startup excluded an invalid archive block, so manual archiving requires the accepted running snapshot",
			"ze config validate "+validateTarget(snap.ConfigPath),
		))
	}

	ac, errResp := selectArchiveEntry(snap.Tree, archiveName, snap.ConfigPath)
	if errResp != nil {
		return errResp
	}

	sys := system.ExtractSystemConfig(snap.Tree)
	notifier := archive.NewPreparedNotifier(snap.ConfigPath, []archive.ArchiveConfig{*ac}, &sys, eventFn)
	errs := notifier(snap.Prepared)
	if len(errs) > 0 {
		return plugin.OperatorErrorResponse(archiveDeliveryError(archiveName, snap.ConfigPath, errs[0]))
	}

	excludedNames := make([]string, 0, len(snap.Excluded))
	for _, excl := range snap.Excluded {
		excludedNames = append(excludedNames, excl.Name)
	}

	var tb textbuf.Buffer
	msg := tb.Str(msgArchivedPrefix).Str(archiveName).
		Str(" to ").Str(archive.RedactURL(ac.Location)).
		Str(" (omitted excluded archive entries: ").Join(excludedNames, ", ").Byte(')').
		String()
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"message": msg,
		},
	}
}

func triggerLiveGeneration(archiveName string, snap *GenerationSnapshot, eventFn archive.EventEmitter) *plugin.Response {
	if snap.ConfigPath == stdinConfigPath {
		return plugin.OperatorErrorResponse(stdinNoSourceError())
	}
	readLive := snap.ReadLive
	if readLive == nil {
		if snap.ConfigPath == "" {
			return plugin.OperatorErrorResponse(noConfigPathError())
		}
		readLive = archive.ReadConfigFromPath(snap.ConfigPath)
	}

	data, tree, err := readLive()
	if err != nil {
		return plugin.OperatorErrorResponse(archiveOperatorError(
			err,
			"could not read configuration for archive "+archiveName,
			"manual archiving reads the daemon's active configuration source and failed before writing any archive",
			"ze config validate "+validateTarget(snap.ConfigPath),
		))
	}

	ac, errResp := selectArchiveEntry(tree, archiveName, snap.ConfigPath)
	if errResp != nil {
		return errResp
	}

	sys := system.ExtractSystemConfig(tree)
	notifier := archive.NewNotifier(snap.ConfigPath, []archive.ArchiveConfig{*ac}, &sys, eventFn)
	errs := notifier(data)
	if len(errs) > 0 {
		return plugin.OperatorErrorResponse(archiveDeliveryError(archiveName, snap.ConfigPath, errs[0]))
	}

	var tb textbuf.Buffer
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"message": tb.Str(msgArchivedPrefix).Str(archiveName).Str(" to ").Str(archive.RedactURL(ac.Location)).String(),
		},
	}
}

func selectArchiveEntry(tree *iconfig.Tree, archiveName, configPath string) (*archive.ArchiveConfig, *plugin.Response) {
	entries := archive.ExtractArchiveEntries(tree)
	if inv, found := findInvalidEntry(entries.Invalid, archiveName); found {
		return nil, plugin.OperatorErrorResponse(archiveOperatorError(
			inv.Cause,
			"archive block "+archiveName+" is invalid",
			"the configured archive entry cannot be used until its setting is corrected",
			"ze config validate "+validateTarget(configPath),
		))
	}

	for i := range entries.Valid {
		if entries.Valid[i].Name == archiveName {
			return &entries.Valid[i], nil
		}
	}

	if len(entries.Valid) == 0 {
		return nil, plugin.OperatorErrorResponse(opererr.New(
			"no archive blocks configured in system { archive { } }",
			"there is no valid archive destination named "+archiveName+" to upload to",
			"set system archive "+archiveName+" location <url>\nset system archive "+archiveName+" source-address auto (unless the location begins with file://)",
		))
	}

	names := make([]string, 0, len(entries.Valid))
	for _, c := range entries.Valid {
		names = append(names, c.Name)
	}
	var tb textbuf.Buffer
	problem := tb.Str("archive block ").Str(archiveName).Str(" not found (available: ").Join(names, ", ").Byte(')').String()
	return nil, plugin.OperatorErrorResponse(opererr.New(
		problem,
		"only archive blocks defined in the active configuration can be triggered manually",
		"ze config archive "+names[0],
	))
}

func findInvalidEntry(entries []archive.InvalidArchiveEntry, name string) (archive.InvalidArchiveEntry, bool) {
	for _, entry := range entries {
		if entry.Name == name {
			return entry, true
		}
	}
	return archive.InvalidArchiveEntry{}, false
}

func standaloneGenerationSnapshot(configPath string) (GenerationSnapshot, *opererr.Error) {
	if configPath == "" {
		return GenerationSnapshot{}, noConfigPathError()
	}
	if configPath == stdinConfigPath {
		return GenerationSnapshot{}, stdinNoSourceError()
	}
	return GenerationSnapshot{
		ConfigPath: configPath,
		ReadLive:   archive.ReadConfigFromPath(configPath),
	}, nil
}

func archiveDeliveryError(archiveName, configPath string, err error) *opererr.Error {
	return archiveOperatorError(
		err,
		"archive "+archiveName+" failed",
		"Ze could not deliver or prune the archive at the configured destination",
		"ze config validate "+validateTarget(configPath),
	)
}

func archiveOperatorError(cause error, problem, why, fix string) *opererr.Error {
	if cause != nil {
		if opErr, ok := errors.AsType[*opererr.Error](cause); ok {
			if cause.Error() == opErr.Error() {
				return opErr
			}
		}
		if rendered, err := opererr.FromRendered(cause.Error()); err == nil {
			if !strings.Contains(rendered.Fix(), "\n") {
				return rendered
			}
		}
	}
	return opererr.Wrap(cause, problem, why, fix)
}

func serverUnavailableError(archiveName string) *opererr.Error {
	return opererr.New(
		"config archive server is not available",
		"manual archiving runs on the running ze daemon",
		"ze config archive "+archiveName,
	)
}

func noConfigPathError() *opererr.Error {
	return opererr.New(
		"no config file path available",
		"the daemon has no configured source path to read for archiving",
		"start ze with a configuration file or stored configuration",
	)
}

func stdinNoSourceError() *opererr.Error {
	return opererr.New(
		"stdin configuration has no rereadable source for archiving",
		"a daemon started from stdin consumes its input once at boot, so manual archiving cannot reread it",
		"start ze from a configuration file or stored configuration",
	)
}

func validateTarget(configPath string) string {
	if configPath == "" {
		return defaultValidateTarget
	}
	if configPath == stdinConfigPath {
		return defaultValidateTarget
	}
	return configPath
}
