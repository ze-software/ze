// Design: docs/architecture/config/yang-config-design.md -- Decided, not built: modules compiled at build time.
// Related: link.go -- linking compiled YANG declarations.

package yang

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// LinkConflict describes the module and declaration that Link could not
// assemble. The caller decides whether to report it as an invalid external
// plugin or a defect in the generated built-in schema.
type LinkConflict struct {
	Kind           LinkConflictKind
	Module         string
	Location       model.Location
	Target         []model.QualifiedName
	Child          string
	Pattern        string
	Cause          error
	ConfigParent   []model.QualifiedName
	PreviousModule string
}

// LinkConflictKind classifies failures to assemble a compiled schema.
type LinkConflictKind uint8

const (
	LinkConflictUnspecified LinkConflictKind = iota
	LinkInvalidModule
	LinkDuplicateModule
	LinkInvalidTarget
	LinkMissingTarget
	LinkNonAugmentableTarget
	LinkInvalidChild
	LinkDuplicateChild
	LinkInvalidPattern
	LinkInvalidDeviation
	LinkInvalidIdentity
	LinkDuplicateEffectiveChild
)

// Error describes the declaration and conflict for a diagnostic.
func (e *LinkConflict) Error() string {
	var message textbuf.Buffer
	if e.Kind == LinkInvalidModule {
		return "missing compiled YANG module or module name"
	}
	if e.Kind == LinkDuplicateModule {
		return message.Str("compiled YANG module ").Quoted(e.Module).Str(" is linked more than once").String()
	}
	message.Str(linkConflictLocation(e.Location)).Str("module ").Quoted(e.Module)
	path := linkConflictPath(e.Target)
	// The two conflicts that carry no location are handled above.
	//exhaustive:ignore
	switch e.Kind {
	case LinkInvalidTarget:
		return message.Str(" has an empty or unqualified graft target ").Quoted(path).String()
	case LinkMissingTarget:
		return message.Str(" graft target ").Quoted(path).Str(" does not exist").String()
	case LinkNonAugmentableTarget:
		return message.Str(" graft target ").Quoted(path).Str(" cannot be augmented").String()
	case LinkInvalidChild:
		return message.Str(" adds an unnamed or unqualified node ").Quoted(e.Child).Str(" to ").Quoted(path).String()
	case LinkDuplicateChild:
		return message.Str(" adds duplicate node ").Quoted(e.Child).Str(" to ").Quoted(path).String()
	case LinkDuplicateEffectiveChild:
		return message.Str(" adds duplicate effective child ").Quoted(e.Child).Str(" under ").Quoted(linkConflictPath(e.ConfigParent)).
			Str(", where a child of that name from module ").Quoted(e.PreviousModule).Str(" already exists. Give the augmenting child a unique name or remove it.").String()
	case LinkInvalidPattern:
		message.Str(" pattern ").Quoted(e.Pattern).Str(" cannot compile: ")
	case LinkInvalidDeviation:
		message.Str(" cannot deviate ").Quoted(path).Str(": ")
	case LinkInvalidIdentity:
		message.Str(" identity ").Quoted(e.Child).Str(" cannot link: ")
	case LinkConflictUnspecified:
		return message.Str(" has an unspecified link conflict").String()
	default:
		// LinkConflict is exported and its kind can also come from a caller.
		return message.Str(" has an unknown link conflict (").Uint(uint64(e.Kind)).Byte(')').String()
	}
	if e.Cause == nil {
		return message.Str("<nil>").String()
	}
	return message.Err(e.Cause).String()
}

// Unwrap returns the cause when the conflict wraps a pattern error.
func (e *LinkConflict) Unwrap() error {
	return e.Cause
}

func (g pendingGraft) conflict(kind LinkConflictKind, child string) *LinkConflict {
	return &LinkConflict{
		Kind: kind, Module: g.module, Location: g.graft.Origin.Location,
		Target: slices.Clone(g.graft.Target), Child: child,
	}
}

func linkConflictLocation(location model.Location) string {
	if location.File == "" {
		return ""
	}
	var text textbuf.Buffer
	text.Str(location.File)
	if location.Line > 0 {
		text.Byte(':').Int(int64(location.Line))
	}
	if location.Column > 0 {
		text.Byte(':').Int(int64(location.Column))
	}
	return text.Str(": ").String()
}

func linkConflictPath(path []model.QualifiedName) string {
	var text textbuf.Buffer
	for _, step := range path {
		text.Byte('/').Str(step.Module).Byte(':').Str(step.Local)
	}
	return text.String()
}
