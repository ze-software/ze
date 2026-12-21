// Design: docs/architecture/api/commands.md — local-data commands, text and bytes answers
// Related: register.go — the registrations these handlers serve
//
// thanks.go answers `ze thanks` with one row per third-party work this binary
// carries, and `ze thanks licence` with the licence document, narrowed to one
// work by the `| limit name <work>` pipe operation (multi-word names quoted).
// Both read internal/core/credits through creditsSource, so a unit test answers
// from a fixture instead of the generated data.

package thanks

import (
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/credits"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The JSON keys of one row, which are also the declared columns, in the order
// the list prints them.
const (
	keyName      = "name"
	keyVersion   = "version"
	keyLicence   = "licence"
	keyCopyright = "copyright"
	keyWhy       = "why"
	keyCategory  = "category"
	keySource    = "source"
)

// What a cell says when a recorded work states no value, so no cell is empty:
// an empty one reads as an answer that was lost. The website's Dependencies
// page states the same two cases (internal/le/site/dependencies.go).
const (
	// holderUnstated is a work whose own files name no copyright holder.
	holderUnstated = "no copyright holder stated"
	// versionUnstated is a work copied from a project that tags no release.
	versionUnstated = "not versioned"
)

// keyWorks is the payload key the list carries its rows under.
const keyWorks = "works"

// operationLimit is the keyed pipe operation (`| limit name <work>`) that
// selects one work by its exact name.
const operationLimit = "limit"

// kindCreditedWork is the value kind of the `name` key of `| limit` on the
// licence document: one credited work's exact name (checkCreditedWork).
const kindCreditedWork = "credited-work"

// creditedWorkOctetsMax bounds a credited work's name; a Go module path is far
// shorter, so a longer value is no work's name.
const creditedWorkOctetsMax = 255

// carriedWorksListed bounds how many carried works the refusal of an unknown
// name lists; `show thanks list` prints them all.
const carriedWorksListed = 16

// commandList is the daemon form of `ze thanks`, which every refusal about a
// work's name offers as the way to see the names. register.go spells it again
// as the literal DaemonPath of its registration, which the YANG/handler
// contract reads from source; TestThanksDaemonPathsMatchTheConstants compares
// the two.
const commandList = "show thanks list"

// commandLicence is the daemon form of `ze thanks licence`, and
// pathLicence its local path. register.go spells commandLicence again as a
// literal DaemonPath, compared by the same test.
const (
	commandLicence = "show thanks licence"
	pathLicence    = "thanks licence"
)

// creditsSource is the credits record the two handlers answer from.
// compiledCredits is the one production implementation.
type creditsSource interface {
	// Works answers one record per carried work, or the reason it cannot.
	Works() ([]credits.Work, error)
	// LicenceDocument answers the licence document of every carried work.
	LicenceDocument() ([]byte, error)
	// LicenceOf answers the licence document of the one work named name, or an
	// error matching credits.ErrUnknownWork when no carried work has that name.
	LicenceOf(name string) ([]byte, error)
}

// compiledCredits answers from internal/core/credits, the record compiled into
// this binary. It holds nothing, so it is safe for concurrent use.
type compiledCredits struct{}

func (compiledCredits) Works() ([]credits.Work, error)        { return credits.Works() }
func (compiledCredits) LicenceDocument() ([]byte, error)      { return credits.LicenceDocument() }
func (compiledCredits) LicenceOf(name string) ([]byte, error) { return credits.LicenceOf(name) }

// workRow is one credited work as the list answers it.
type workRow struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Licence   string `json:"licence"`
	Copyright string `json:"copyright"`
	Why       string `json:"why"`
	Category  string `json:"category"`
	Source    string `json:"source"`
}

// listHandler answers `ze thanks` and `show thanks list` from source: one row
// per carried work, or a refusal saying why there is no list.
func listHandler(source creditsSource) command.LocalDataHandler {
	return func(command.ValidatedArgs) command.LocalAnswer {
		works, err := source.Works()
		// A module with no record is still a row; the list is answered in
		// full and the command exits non-zero naming each such module.
		var unrecorded *credits.UnrecordedError
		if err != nil && !errors.As(err, &unrecorded) {
			return creditsRefusal("ze thanks", err)
		}
		// Every binary links Go's own library, so a record that answers no
		// work is a defect of the record, never a binary that carries none.
		if len(works) == 0 {
			return command.LocalRefusal(1, opererr.New(
				"ze thanks found no work in this binary's credits record",
				"every binary carries at least Go's own library, so the build that made this binary is defective and must be redone",
				"./le deps credits check"))
		}
		rows := make([]workRow, 0, len(works))
		for index := range works {
			work := &works[index]
			rows = append(rows, workRow{
				Name:      work.Name,
				Version:   stated(work, work.Version, versionUnstated),
				Licence:   work.Licence,
				Copyright: stated(work, work.Copyright, holderUnstated),
				Why:       stated(work, work.Why, credits.NotRecorded),
				Category:  work.Group,
				Source:    stated(work, work.Source, credits.NotRecorded),
			})
		}
		answer := command.LocalAnswer{Payload: map[string]any{keyWorks: rows}}
		return withUnrecorded(answer, unrecorded)
	}
}

// stated answers value, or what its cell says when work has none: unstated for
// a recorded work, "not recorded" for a linked module with no record.
func stated(work *credits.Work, value, unstated string) string {
	if value != "" {
		return value
	}
	if work.Unrecorded {
		return credits.NotRecorded
	}
	return unstated
}

// licenceHandler answers `ze thanks licence` and `show thanks licence` from
// source: the whole licence document, or one work's under `| limit name <work>`.
func licenceHandler(source creditsSource) command.LocalDataHandler {
	return func(args command.ValidatedArgs) command.LocalAnswer {
		operations := args.PipeOperations()
		if len(operations) == 0 {
			document, err := source.LicenceDocument()
			var unrecorded *credits.UnrecordedError
			if err != nil && !errors.As(err, &unrecorded) {
				return creditsRefusal("ze thanks licence", err)
			}
			return withUnrecorded(command.LocalAnswer{Payload: command.Blob(document)}, unrecorded)
		}
		if len(operations) > 1 {
			var fix textbuf.Buffer
			fix.Str(commandLicence).Str(" | ").Str(operationLimit).Byte(' ').Str(keyName)
			if len(operations[0].Args) >= 2 && operations[0].Args[1] != "" {
				fix.Byte(' ')
				command.WriteInvocationValue(&fix, operations[0].Args[1])
			} else {
				fix.Str(" <work>")
			}
			return command.LocalRefusal(1, opererr.New(
				"the limit operation is given more than once",
				"the licence document narrows to one work at a time",
				fix.String()))
		}
		op := operations[0]
		if !strings.EqualFold(op.Name, operationLimit) {
			return command.LocalRefusal(1, opererr.New(
				"unknown pipe operation "+op.Name,
				"narrow the licence document with | limit name <work>",
				commandLicence+" | "+operationLimit+" "+keyName+" <work>"))
		}
		if len(op.Args) != 2 {
			return command.LocalRefusal(1, opererr.New(
				"the limit operation requires name and one work value",
				"quote a work name containing spaces so it passes as one value",
				commandLicence+` | `+operationLimit+` `+keyName+` "Go standard library and runtime"`))
		}
		if !strings.EqualFold(op.Args[0], keyName) {
			return command.LocalRefusal(1, opererr.New(
				"limit does not accept key "+op.Args[0],
				"only key name is supported on "+commandLicence,
				commandLicence+" | "+operationLimit+" "+keyName+" <work>"))
		}
		// The credited-work kind judged the value's form before the handler
		// ran, so an empty or malformed name never reaches here.
		name := op.Args[1]
		document, err := source.LicenceOf(name)
		if errors.Is(err, credits.ErrUnknownWork) {
			return command.LocalRefusal(1, opererr.Wrap(err,
				"no work named "+name+" is carried by this binary",
				unknownWorkWhy(source),
				commandList))
		}
		if errors.Is(err, credits.ErrNotRecorded) {
			return command.LocalRefusal(1, opererr.Wrap(err,
				"no licence text of "+name+" is compiled into this binary",
				"the binary links the module and the declaration it was built from has no entry for it, "+
					"so it must be declared in website/data/dependencies.json and the binary rebuilt",
				"./le deps credits update"))
		}
		if err != nil {
			return creditsRefusal("ze thanks licence", err)
		}
		return command.LocalAnswer{Payload: command.Blob(document)}
	}
}

// unknownWorkWhy answers the why of the refusal of a name no carried work has:
// the works this binary carries, sorted, at most carriedWorksListed of them,
// each written as it is typed after `| limit name` (quoted when it holds a
// space). A record that cannot list its works answers the rule alone, and the
// fix, `show thanks list`, then names the reason.
func unknownWorkWhy(source creditsSource) string {
	const rule = "the limit name operation selects one work by its exact name, as the list prints it"
	works, err := source.Works()
	var unrecorded *credits.UnrecordedError
	if err != nil && !errors.As(err, &unrecorded) {
		return rule
	}
	if len(works) == 0 {
		return rule
	}
	names := make([]string, 0, len(works))
	for i := range works {
		names = append(names, works[i].Name)
	}
	slices.Sort(names)
	var why textbuf.Buffer
	why.Str(rule).Str("; the works this binary carries are ")
	for i, name := range names[:min(len(names), carriedWorksListed)] {
		if i > 0 {
			why.Str(", ")
		}
		command.WriteInvocationValue(&why, name)
	}
	if len(names) > carriedWorksListed {
		why.Str(" and ").Int(int64(len(names) - carriedWorksListed)).Str(" more")
	}
	return why.String()
}

// checkCreditedWork is the check of the credited-work value kind: a work's
// exact name as the thanks list prints it. It judges the form only, so it
// stays bounded and reads no registry; whether a work of that name is carried
// is the handler's answer (unknownWorkWhy). A work name is a Go module path or
// a declared work's title, never empty, never longer than creditedWorkOctetsMax
// octets, and never holding a control character.
func checkCreditedWork(value string) (string, command.ValueVerdict, string) {
	if value == "" {
		return "", command.ValueMalformed, ""
	}
	if len(value) > creditedWorkOctetsMax {
		return "", command.ValueMalformed, ""
	}
	for i := range len(value) {
		if value[i] < ' ' {
			return "", command.ValueMalformed, ""
		}
		if value[i] == 0x7f {
			return "", command.ValueMalformed, ""
		}
	}
	return value, command.ValueAccepted, ""
}

// withUnrecorded makes answer exit non-zero, naming every module this binary
// links that has no credits record, when there is one. The answer keeps its
// payload: the list still holds a row for each module, and the document says
// which texts it lacks.
func withUnrecorded(answer command.LocalAnswer, unrecorded *credits.UnrecordedError) command.LocalAnswer {
	if unrecorded == nil {
		return answer
	}
	answer.Code = 1
	answer.Diagnostic = command.LocalErrorLine(opererr.Wrap(unrecorded,
		"this binary links "+strings.Join(unrecorded.Modules, ", ")+" with no licence or copyright recorded",
		"each module the binary carries must be credited with its licence, so each needs an entry in "+
			"website/data/dependencies.json and the binary rebuilt",
		"./le deps credits update"))
	return answer
}

// creditsRefusal answers the refusal of a command whose credits record cannot
// answer. No operator action on the box repairs it: the record is compiled in
// at build time, so the binary came from a build that skipped generating it,
// and whoever builds Ze fixes it by generating the record and building again.
func creditsRefusal(invocation string, cause error) command.LocalAnswer {
	// Without build information the binary cannot tell which modules it
	// links. The Go toolchain records it in every module-mode build, which is
	// what the ./ze launcher of the Ze repository makes.
	if errors.Is(cause, credits.ErrNoBuildInfo) {
		return command.LocalRefusal(1, opererr.Wrap(cause,
			invocation+" cannot list the third-party works this binary carries",
			"the list is read from the build information a module-mode build records, "+
				"so this binary must be rebuilt from the Ze repository with the ./ze launcher",
			"./ze thanks"))
	}
	return command.LocalRefusal(1, opererr.Wrap(cause,
		invocation+" cannot list the third-party works this binary carries",
		"the credits record compiled into this binary cannot be read, so it must be regenerated and the binary rebuilt from the Ze repository",
		"./le deps credits update"))
}
