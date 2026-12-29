// Design: docs/architecture/doctor-and-health-checks.md -- a saved draft that nobody can read stops every editor of its configuration
// Related: history_diagnostic.go -- registers the check
// Related: doctor_codes.go -- explains its code
// Related: editor_unread_text.go -- newUnreadText, which keeps the number of the refused line and not its text

package cli

import (
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/zefs"
)

// draftDoctorFix is typed in the editor of the configuration the row names.
const draftDoctorFix = "discard saved all"

// draftState is what the check knows about one saved draft.
type draftState int

const (
	// draftReadable: it parses, there is none, or another check reports why this
	// one cannot tell.
	draftReadable draftState = iota
	// draftDamaged: it does not parse.
	draftDamaged
	// draftUndecided: it does not parse, and the refused line can be a good setting
	// of an external plugin.
	draftUndecided
)

// draftDoctorCheck runs before the configuration is loaded, so that a refused
// configuration does not hide its draft.
var draftDoctorCheck = diagnostic.DoctorCheck{
	Name:         "config-draft-unreadable",
	Phase:        diagnostic.DoctorPhasePreConfig,
	Component:    "cli",
	Dependencies: []string{"storage"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeDoctorConfigDraftUnreadable},
	Check:        checkUnreadableDrafts,
}

// checkUnreadableDrafts answers one row for each saved draft that does not parse:
// an error, or a warning when the reason can be a plugin that is not known yet. A
// draft whose configuration is not listed has no editor to clear it in,
// so it gets none.
func checkUnreadableDrafts(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	// refuse-by-default: guards draftDoctorCheck -- with no store there is no draft, and doctor-storage-unavailable reports the store
	if ctx.Store == nil {
		return nil
	}
	keys, err := ctx.Store.ListKeys(zefs.KeyFileActive.Prefix())
	// refuse-by-default: guards draftDoctorCheck -- the store-integrity check reports a store that does not list its keys
	if err != nil {
		return nil
	}
	var rows []diagnostic.Diagnostic
	for _, key := range keys {
		configKey, isDraft := strings.CutSuffix(key, storage.EditorDraftSuffix)
		if !isDraft {
			continue
		}
		if !slices.Contains(keys, configKey) {
			continue
		}
		state, line, plugins := savedDraftState(ctx.Store, configKey)
		if state == draftReadable {
			continue
		}
		rows = append(rows, savedDraftRow(configKey, state, line, plugins))
	}
	return rows
}

// savedDraftState parses the saved draft of the configuration at configKey as the
// editor does. line is the refused line, or 0 when the parser names none. plugins
// are the ones that can be why it is refused.
func savedDraftState(store storage.Storage, configKey string) (state draftState, line int, plugins []string) {
	data, err := store.ReadKey(DraftPath(configKey))
	// refuse-by-default: guards checkUnreadableDrafts -- the draft went away since the listing, or its key is damaged and the store-integrity check reports it
	if err != nil {
		return draftReadable, 0, nil
	}
	schema, err := config.YANGSchema()
	// refuse-by-default: guards checkUnreadableDrafts -- no text can be judged without the schema, and doctor-config-parse reports that it does not load
	if err != nil {
		return draftReadable, 0, nil
	}
	_, _, _, err = config.ParseDraft(string(data), config.NewSetParser(schema))
	if err == nil {
		return draftReadable, 0, nil
	}
	unread := newUnreadText(data, err)
	if errors.Is(unread, config.ErrDraftNoHeader) {
		return draftDamaged, 1, nil // The header is the first line, and no schema is needed to miss it.
	}
	content, readErr := store.ReadKey(configKey)
	if readErr != nil {
		// The plugins are unknown, and store-integrity reports the damaged key.
		return draftUndecided, unread.line, nil
	}
	if plugins = pluginsBehind(string(content), err); len(plugins) != 0 {
		return draftUndecided, unread.line, plugins
	}
	return draftDamaged, unread.line, nil
}

// savedDraftRow holds nothing of the draft but the number of the line,
// because the line can hold a secret.
func savedDraftRow(configKey string, state draftState, line int, plugins []string) diagnostic.Diagnostic {
	name := configtext.QuoteCommandWord(strings.TrimPrefix(configKey, zefs.KeyFileActive.Prefix()))
	var message textbuf.Buffer
	message.Str("The saved draft of ").Str(name).Str(" cannot be read")
	if line != 0 {
		message.Str(" (line ").Int(int64(line)).Byte(')')
	}
	if state == draftUndecided {
		return diagnostic.Diagnostic{
			Code:     codeDoctorConfigDraftUnreadable,
			Severity: diagnostic.SeverityWarning,
			Message:  message.Str(undecidedReason(plugins)).String(),
			Path:     DraftPath(configKey),
			Line:     line,
			Fix:      showDoctorFix,
		}
	}
	message.Str(", so nobody can save, commit or discard. Open it with ze config edit ").Str(name).
		Str(" and type the command below. It asks before it removes anything")
	return diagnostic.Diagnostic{
		Code:     codeDoctorConfigDraftUnreadable,
		Severity: diagnostic.SeverityError,
		Message:  message.String(),
		Path:     DraftPath(configKey),
		Line:     line,
		Fix:      draftDoctorFix,
	}
}

// undecidedReason ends the message about a draft that may be a good one.
func undecidedReason(plugins []string) string {
	if len(plugins) == 0 {
		return ", and neither can its configuration, so nobody can tell whether the draft is damaged. " +
			"Repair the configuration, then type the command below"
	}
	return ". " + pluginDoubt(plugins) + ", then type the command below"
}
