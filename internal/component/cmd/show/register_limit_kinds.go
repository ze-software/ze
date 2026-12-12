// Design: docs/architecture/api/commands.md — per-command declarations: value kinds and default selectors
// Related: op_pipe.go — the `| limit` keys these kinds type, and the owner's refusal of a name it does not hold
// Related: show.go — the pipe filters whose keys name these kinds

package show

import (
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/ze-software/ze/internal/component/command"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/events"
)

// The value kinds this package owns, named by the `| limit` keys of its
// commands. event-namespace and subsystem-name are registered here and not
// by the registries they read (internal/core/events, internal/core/drift),
// because a core package cannot import internal/component/command.
const (
	kindSubsystemName     = "subsystem-name"
	kindEventNamespace    = "event-namespace"
	kindGoroutineMode     = "goroutine-mode"
	kindBadPacketProtocol = "bad-packet-protocol"
	kindAuditAction       = "audit-action"
	kindAuditSurface      = "audit-surface"
	kindAuditTime         = "audit-time"
	kindTraceSnapshotID   = "trace-snapshot-id"
)

// goroutineModeRetiredWhy is the why of a retired positional goroutine mode;
// a word after the command is the plugin to inspect.
const goroutineModeRetiredWhy = "the goroutine mode moved to | limit mode; a word after the command names the plugin to inspect"

// wordLenMax bounds a value judged as one word, as the generic name kind does.
const wordLenMax = 255

// traceIDPrefix is the prefix flightrec gives every snapshot identifier
// (flightrec.formatSnapshotID), and traceIDDigitsMax the digits of a uint64.
const (
	traceIDPrefix    = "trace-"
	traceIDDigitsMax = 20
)

func init() {
	// The drift subsystems are registered at run time, by local checks and by
	// a remote lister that asks the plugins, so no process but the daemon holds
	// the set. The kind judges the form and handleShowSystemDrift refuses a
	// subsystem drift.Check does not know, listing the registered ones.
	command.RegisterValueKind(command.ValueKind{
		Name: kindSubsystemName, Check: checkWord,
		Noun: "drift subsystem", Plural: "drift subsystems", Example: "fib",
		Form: "A drift subsystem is one word, the name ze show system drift lists",
	})
	command.RegisterValueKind(command.ValueKind{
		Name: kindEventNamespace, Check: checkEventNamespace,
		Noun: "event namespace", Plural: "event namespaces", Example: "config",
		Enumerate: eventNamespaces,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: kindGoroutineMode, Check: checkGoroutineMode,
		Noun: "goroutine mode", Plural: "goroutine modes", Example: goroutineModeBlocked,
		Enumerate: func() []string { return slices.Clone(goroutineModes) },
	})
	// Any component may record a bad packet under its own protocol name
	// (taskguard records the component that panicked), so the set is open and
	// the kind judges the form; the ring matches it without regard to case.
	command.RegisterValueKind(command.ValueKind{
		Name: kindBadPacketProtocol, Check: checkBadPacketProtocol,
		Noun: "bad-packet protocol", Plural: "bad-packet protocols", Example: "bgp",
		Form: "A bad-packet protocol is one word, the protocol column of ze show system bad-packets",
	})
	// Each builtin RPC registration declares the audit action it records
	// (pluginserver.RPCRegistration.AuditAction), so the actions are an open
	// set and the kind judges the form, as the surfaces are matched exactly.
	command.RegisterValueKind(command.ValueKind{
		Name: kindAuditAction, Check: checkWord,
		Noun: "audit action", Plural: "audit actions", Example: "config-commit",
		Form: "An audit action is one word, the action column of ze show audit",
	})
	command.RegisterValueKind(command.ValueKind{
		Name: kindAuditSurface, Check: checkWord,
		Noun: "audit surface", Plural: "audit surfaces", Example: "ssh",
		Form: "An audit surface is one word, the surface column of ze show audit",
	})
	command.RegisterValueKind(command.ValueKind{
		Name: kindAuditTime, Check: checkAuditTime,
		Noun: "audit time", Plural: "audit times", Example: "2026-09-15T08:00:00Z",
		Form: "An audit time is an RFC 3339 instant such as 2026-09-15T08:00:00Z",
	})
	command.RegisterValueKind(command.ValueKind{
		Name: kindTraceSnapshotID, Check: checkTraceSnapshotID,
		Noun: "trace snapshot ID", Plural: "trace snapshot IDs", Example: "trace-1",
		Form: "A trace snapshot ID is trace- and a number, as ze show system trace lists it",
	})

	// `label` is a ze:modifier group of `show metrics`, never a command, so
	// the selector is declared on the command alone: the dispatcher resolves
	// `show metrics label <key> <value>` to `show metrics` and reads it there.
	command.RegisterDefaultSelector([]string{cmdShowMetrics}, command.SelectByKey(limitKeyName))
	command.RegisterDefaultSelector([]string{cmdShowSystemTrace}, command.SelectByKey(limitKeyID))
	command.RegisterDefaultSelector([]string{cmdShowWarnings, cmdShowErrors}, command.SelectByKey(limitKeySource))
	command.RegisterDefaultSelector([]string{cmdShowAudit}, command.SelectByKey(limitKeyActor))
	command.RegisterDefaultSelector([]string{cmdShowEventRecent}, command.SelectByKey(limitKeyNamespace))
	command.RegisterDefaultSelector([]string{
		cmdShowSystemGoroutines, cmdShowSystemProfile, cmdShowRuntimeMemory, cmdShowSystemMemory,
	}, command.SelectByKey(limitKeyPlugin))
	// The retired positional mode words, which the handler refused with the
	// `| limit mode` fix before the default key `plugin` took the word (AC-9:
	// a one-word retired spelling a handler answered is declared, so the
	// default never swallows it). `summary` is the `| summary` view, which
	// the dispatcher runs before any retired spelling.
	command.RegisterRetiredSpellings([]string{cmdShowSystemGoroutines},
		command.RetiredSpelling{Pattern: goroutineModeBlocked, Why: goroutineModeRetiredWhy,
			Replacement: cmdShowSystemGoroutines + " | " + pipeOpLimit + " " + limitKeyMode + " " + goroutineModeBlocked},
		command.RetiredSpelling{Pattern: goroutineModeFull, Why: goroutineModeRetiredWhy,
			Replacement: cmdShowSystemGoroutines + " | " + pipeOpLimit + " " + limitKeyMode + " " + goroutineModeFull},
	)
	command.RegisterDefaultSelector([]string{cmdShowSystemDrift}, command.SelectByKey(limitKeySubsystem))
	command.RegisterDefaultSelector([]string{cmdShowSystemBadPackets}, command.SelectByKey(limitKeyProtocol))
	command.RegisterDefaultSelector([]string{cmdShowSystemReload}, command.SelectByKey(limitKeyOperation))
}

// pluginNameKinds types the `| limit plugin` key of the plugin inspection
// commands by the kind the plugin server registers.
var pluginNameKinds = map[string]string{limitKeyPlugin: pluginserver.ValueKindPluginName}

// checkWord accepts one word of at most wordLenMax bytes with no space and no
// control character, as typed: the form of a value its owner matches exactly.
func checkWord(value string) (string, command.ValueVerdict, string) {
	if value == "" {
		return "", command.ValueMalformed, ""
	}
	if len(value) > wordLenMax {
		return "", command.ValueMalformed, ""
	}
	for _, r := range value {
		if unicode.IsSpace(r) {
			return "", command.ValueMalformed, ""
		}
		if unicode.IsControl(r) {
			return "", command.ValueMalformed, ""
		}
	}
	return value, command.ValueAccepted, ""
}

// checkBadPacketProtocol accepts one word, answered lowered: the bad-packet
// ring matches the protocol without regard to case.
func checkBadPacketProtocol(value string) (string, command.ValueVerdict, string) {
	word, verdict, reason := checkWord(value)
	if verdict != command.ValueAccepted {
		return "", verdict, reason
	}
	return strings.ToLower(word), command.ValueAccepted, ""
}

// checkEventNamespace accepts a namespace the event registry holds, as the
// event ring records only events of a registered namespace.
func checkEventNamespace(value string) (string, command.ValueVerdict, string) {
	if _, verdict, reason := checkWord(value); verdict != command.ValueAccepted {
		return "", verdict, reason
	}
	if !events.IsValidNamespace(value) {
		return "", command.ValueUnknown, ""
	}
	return value, command.ValueAccepted, ""
}

// eventNamespaces answers every namespace the event registry holds, sorted.
func eventNamespaces() []string {
	byNamespace := events.AllEventTypes()
	names := make([]string, 0, len(byNamespace))
	for name := range byNamespace {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// checkGoroutineMode accepts one of goroutineModes.
func checkGoroutineMode(value string) (string, command.ValueVerdict, string) {
	if slices.Contains(goroutineModes, value) {
		return value, command.ValueAccepted, ""
	}
	if _, verdict, reason := checkWord(value); verdict != command.ValueAccepted {
		return "", verdict, reason
	}
	return "", command.ValueUnknown, ""
}

// checkAuditTime accepts what show audit's parse accepts, an RFC 3339
// instant, as typed.
func checkAuditTime(value string) (string, command.ValueVerdict, string) {
	if _, err := time.Parse(time.RFC3339, value); err != nil {
		return "", command.ValueMalformed, ""
	}
	return value, command.ValueAccepted, ""
}

// checkTraceSnapshotID accepts trace- followed by a decimal number, the form
// flightrec gives a snapshot identifier, as typed. The handler refuses an
// identifier no captured snapshot carries.
func checkTraceSnapshotID(value string) (string, command.ValueVerdict, string) {
	digits, found := strings.CutPrefix(value, traceIDPrefix)
	if !found {
		return "", command.ValueMalformed, ""
	}
	if digits == "" {
		return "", command.ValueMalformed, ""
	}
	if len(digits) > traceIDDigitsMax {
		return "", command.ValueMalformed, ""
	}
	for i := range len(digits) {
		if digits[i] < '0' {
			return "", command.ValueMalformed, ""
		}
		if digits[i] > '9' {
			return "", command.ValueMalformed, ""
		}
	}
	return value, command.ValueAccepted, ""
}
