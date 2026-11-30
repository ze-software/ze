// Design: docs/contributing/testing.md -- lint coverage owes only the files a Linux build can select
// Related: matrix.go -- the Linux passes whose architectures the predicate tries
// Related: verifylint.go -- the tracked-file coverage claim that leaves the other files out
package golint

import (
	"fmt"
	"go/build"
	"go/build/constraint"
	"io"
	"path"
	"runtime"
	"slices"
	"strings"
)

// freeTagsMax bounds the tags one file's constraint may leave free. Every
// assignment of them is tried, so the cost doubles with each tag; a constraint
// past the bound is refused rather than judged on a guess.
const freeTagsMax = 12

// probeArch is the architecture knownTarget asks the file-name rule under.
const probeArch = "amd64"

// linuxArches returns every GOARCH a Linux pass of passes builds for, in
// first-seen order. A pass that names no GOARCH builds for the host's, so the
// host architecture joins the set when one does. A pass that names no GOOS is
// counted as a Linux one: on a Linux host it is.
func linuxArches(passes []Flavor) []string {
	arches := make([]string, 0, 4)
	for _, pass := range passes {
		if !linuxGOOS(pass.GOOS) {
			continue
		}
		arch := pass.GOARCH
		if arch == "" {
			arch = runtime.GOARCH
		}
		if !slices.Contains(arches, arch) {
			arches = append(arches, arch)
		}
	}
	return arches
}

// linuxGOOS reports whether a pass's GOOS builds for Linux; an empty one is
// the host's, which linuxArches counts as Linux.
func linuxGOOS(goos string) bool {
	switch goos {
	case "", goosLinux:
		return true
	}
	return false
}

// linuxSelectable reports whether a Linux build for one of arches could select
// the file at repository path name, whose //go:build expression is
// constraintText ("" when the file has none).
//
// The file-name suffix is judged by the Go toolchain's own rule
// (build.Context.MatchFile). In the expression, linux and unix hold, an
// architecture holds when it is the one tried, every other operating system
// and architecture the toolchain knows is false, a dotted tag (a release or
// tool tag) holds when the toolchain sets it, and every other tag, cgo and
// the project tags included, is free: the file is selectable when some
// assignment of the free tags selects it. A file that needs a tag no pass sets
// therefore stays owed, and the coverage claim names it until a flavor lints
// it.
func linuxSelectable(name, constraintText string, arches []string) (bool, error) {
	if len(arches) == 0 {
		return false, fmt.Errorf("judge %s: the matrix names no Linux architecture to try", name)
	}
	base := path.Base(name)
	if constraintText == "" {
		return linuxNamed(name, base, arches)
	}
	expr, err := constraint.Parse("//go:build " + constraintText)
	if err != nil {
		return false, fmt.Errorf("parse the build constraint of %s: %w", name, err)
	}
	free, err := freeTags(expr)
	if err != nil {
		return false, fmt.Errorf("judge %s: %w", name, err)
	}
	if len(free) > freeTagsMax {
		return false, fmt.Errorf("judge %s: its build constraint leaves %d tags free, more than the %d the predicate tries every assignment of", name, len(free), freeTagsMax)
	}
	for _, arch := range arches {
		named, err := linuxFileName(base, arch)
		if err != nil {
			return false, fmt.Errorf("judge the file name of %s: %w", name, err)
		}
		if !named {
			continue
		}
		for assignment := range uint(1) << len(free) {
			holds := func(tag string) bool { return linuxTag(tag, arch, free, assignment) }
			if expr.Eval(holds) {
				return true, nil
			}
		}
	}
	return false, nil
}

// linuxNamed reports whether the file name base of the file at name is
// selected under GOOS=linux for one of arches. It judges a file with no
// //go:build line, which only its name can leave out.
func linuxNamed(name, base string, arches []string) (bool, error) {
	for _, arch := range arches {
		named, err := linuxFileName(base, arch)
		if err != nil {
			return false, fmt.Errorf("judge the file name of %s: %w", name, err)
		}
		if named {
			return true, nil
		}
	}
	return false, nil
}

// linuxTag answers one tag of a constraint under GOOS=linux, the architecture
// arch and one assignment of the free tags, a bit per free tag in order.
func linuxTag(tag, arch string, free []string, assignment uint) bool {
	if tag == goosLinux {
		return true
	}
	if tag == "unix" {
		return true
	}
	if tag == arch {
		return true
	}
	if tag == runtime.Compiler {
		return true
	}
	if index := slices.Index(free, tag); index >= 0 {
		return assignment&(uint(1)<<index) != 0
	}
	if slices.Contains(build.Default.ReleaseTags, tag) {
		return true
	}
	return slices.Contains(build.Default.ToolTags, tag)
}

// freeTags returns the tags of expr, in first-seen order, that no Linux build
// fixes: everything but linux and unix, the systems and architectures the
// toolchain knows, the compilers, and the dotted release and tool tags.
func freeTags(expr constraint.Expr) ([]string, error) {
	free := make([]string, 0)
	// The tags come from a walk of the expression rather than from Eval, which
	// short-circuits and so never shows a tag behind an answered && or ||.
	for _, tag := range expressionTags(expr) {
		if slices.Contains(free, tag) {
			continue
		}
		fixed, err := fixedTag(tag)
		if err != nil {
			return nil, err
		}
		if !fixed {
			free = append(free, tag)
		}
	}
	return free, nil
}

// expressionTags lists every tag expr names, in source order. The recursion is
// bounded by the depth of one //go:build line, which buildConstraint caps by
// reading at most the first 4096 bytes of a file.
func expressionTags(expr constraint.Expr) []string {
	switch node := expr.(type) {
	case *constraint.TagExpr:
		return []string{node.Tag}
	case *constraint.NotExpr:
		return expressionTags(node.X)
	case *constraint.AndExpr:
		return append(expressionTags(node.X), expressionTags(node.Y)...)
	case *constraint.OrExpr:
		return append(expressionTags(node.X), expressionTags(node.Y)...)
	}
	return nil
}

// fixedTag reports whether a Linux build fixes tag's value, so it is not free.
func fixedTag(tag string) (bool, error) {
	switch tag {
	case goosLinux, "unix", "gc", "gccgo":
		return true, nil
	}
	if strings.Contains(tag, ".") {
		return true, nil
	}
	return knownTarget(tag)
}

// knownTarget reports whether tag names an operating system or architecture
// the Go toolchain knows. The toolchain does not export its lists, so the
// question goes to its own file-name rule: under linux/amd64 a file named
// x_<tag>.go is left out exactly when tag is a known system or architecture
// other than linux and amd64. No system or architecture name holds an
// underscore, and one in tag would make the rule read its last element alone.
func knownTarget(tag string) (bool, error) {
	switch tag {
	case goosLinux, probeArch:
		return true, nil
	}
	if strings.Contains(tag, "_") {
		return false, nil
	}
	named, err := linuxFileName("x_"+tag+".go", probeArch)
	if err != nil {
		return false, err
	}
	return !named, nil
}

// linuxFileName reports whether the Go toolchain's file-name rule selects a
// file named base for GOOS=linux and arch. The file is never read: the
// context opens a stub with no constraint, so only the name decides.
func linuxFileName(base, arch string) (bool, error) {
	ctxt := build.Context{
		GOOS:     goosLinux,
		GOARCH:   arch,
		Compiler: runtime.Compiler,
		JoinPath: path.Join,
		OpenFile: func(string) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("package stub\n")), nil
		},
	}
	selected, err := ctxt.MatchFile(".", base)
	if err != nil {
		return false, fmt.Errorf("match the file name %s under linux/%s: %w", base, arch, err)
	}
	return selected, nil
}
