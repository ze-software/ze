// Design: docs/architecture/plugin/feature-gates.md -- the schema of an opt-in package
// Overview: pluginimports.go -- discoverSchemas, which leaves out what this file answers
// Related: ../../../test/buildflavor/buildflavor.go -- Shipped, the tags of each shipped flavor

package pluginimports

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
	"github.com/ze-software/ze/internal/test/buildflavor"
)

// judgedTagPrefix starts every tag whose value a shipped flavor decides.
const judgedTagPrefix = "ze_"

// taggedImporter is one hand-written file that carries a build line and
// blank-imports at least one schema package.
type taggedImporter struct {
	file    string // relative to the checkout
	line    constraint.Expr
	schemas []string // import paths
}

// optInSchemas answers the packages of schemas that no shipped ze may link,
// each with the files that opt a build into it. A file opts in when its build
// line holds in no shipped flavor. A package is opt-in when such a file
// blank-imports it and no tagged file of a shipped flavor does.
//
// The tagged import is the one declaration, so this names no package and no
// feature. Its cost is that a file under a tag no shipped build sets takes an
// ordinary package out of every shipped ze by importing it.
// TestOptInSchemaLeftToItsTaggedImport compares the answer for the checkout
// with the packages expected, so such an import fails there.
//
// An importer with no build line is not read: it says nothing about which
// builds link the package.
func optInSchemas(root string, schemas []string) (map[string][]string, error) {
	importers, err := taggedSchemaImporters(root, schemas)
	if err != nil {
		return nil, err
	}
	optIn := map[string][]string{}
	if len(importers) == 0 {
		return optIn, nil
	}
	flavors, err := shippedTagSets(root)
	if err != nil {
		return nil, err
	}

	shipped := map[string]bool{}
	for _, importer := range importers {
		inShipped := slices.ContainsFunc(flavors, func(tags []string) bool {
			return canEvaluate(importer.line, tags, true)
		})
		for _, schema := range importer.schemas {
			if inShipped {
				shipped[schema] = true
				continue
			}
			optIn[schema] = append(optIn[schema], importer.file)
		}
	}
	for schema := range shipped {
		delete(optIn, schema)
	}

	return optIn, nil
}

// shippedTagSets answers the tags each shipped flavor sets: its own, and every
// feature gate.
func shippedTagSets(root string) ([][]string, error) {
	flavors, err := buildflavor.Shipped(root)
	if err != nil {
		return nil, fmt.Errorf("a tagged file imports a schema package, and which builds ship cannot be told: %w", err)
	}
	gates, err := repofeaturetags.DaemonTags(root)
	if err != nil {
		return nil, fmt.Errorf("a tagged file imports a schema package, and which gates ship cannot be told: %w; restore %s from git",
			err, featureGatesManifest)
	}

	sets := make([][]string, 0, len(flavors))
	for _, flavor := range flavors {
		sets = append(sets, slices.Concat(flavor.Tags, gates))
	}

	return sets, nil
}

// canEvaluate reports whether line can evaluate to want in a build that sets,
// of the ze_* tags, exactly those of tags.
//
// Any other tag (an operating system, an architecture, a test tag) can be
// either, so it answers yes for true and for false alike, negated or not. Each
// use of such a tag is judged apart: `linux && !linux` counts as a line that
// can hold. Both choices err toward keeping the package in the composition
// root.
//
// Recursion is bounded by the one build line it reads.
func canEvaluate(line constraint.Expr, tags []string, want bool) bool {
	switch e := line.(type) {
	case *constraint.AndExpr:
		if want {
			return canEvaluate(e.X, tags, true) && canEvaluate(e.Y, tags, true)
		}
		return canEvaluate(e.X, tags, false) || canEvaluate(e.Y, tags, false)
	case *constraint.OrExpr:
		if want {
			return canEvaluate(e.X, tags, true) || canEvaluate(e.Y, tags, true)
		}
		return canEvaluate(e.X, tags, false) && canEvaluate(e.Y, tags, false)
	case *constraint.NotExpr:
		return canEvaluate(e.X, tags, !want)
	case *constraint.TagExpr:
		if !strings.HasPrefix(e.Tag, judgedTagPrefix) {
			return true
		}
		return slices.Contains(tags, e.Tag) == want
	default:
		// The standard library owns the set of expressions. One this code does
		// not know can be either, as a tag it does not judge can.
		return true
	}
}

// taggedSchemaImporters answers every hand-written, non-test Go file under
// cmd/ and internal/ that carries a build line and blank-imports one of
// schemas. The composition root's own directory is not read, because the
// generator would then judge its own output.
func taggedSchemaImporters(root string, schemas []string) ([]taggedImporter, error) {
	var importers []taggedImporter

	for _, top := range []string{"cmd", "internal"} {
		dir := filepath.Join(root, top)
		if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
			continue // a tree that holds no such directory holds no importer in it
		}

		err := filepath.WalkDir(dir, func(pathname string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			name := d.Name()
			if !strings.HasSuffix(name, ".go") {
				return nil
			}
			if strings.HasSuffix(name, "_test.go") {
				return nil
			}
			relative := discoveryPath(root, pathname)
			if isTestTree(relative) {
				return nil
			}
			if path.Dir(relative) == allDir {
				return nil
			}

			importer, found, readErr := readTaggedImporter(pathname, relative, schemas)
			if readErr != nil {
				return readErr
			}
			if found {
				importers = append(importers, importer)
			}

			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	return importers, nil
}

// readTaggedImporter reads one file, and reports false for one that carries no
// build line, is generated, or blank-imports none of schemas.
func readTaggedImporter(pathname, relative string, schemas []string) (taggedImporter, bool, error) {
	source, err := os.ReadFile(pathname) //nolint:gosec // a build tool reads the checkout it was pointed at
	if err != nil {
		return taggedImporter{}, false, fmt.Errorf("cannot tell which schema packages %s links: %w; restore the file or remove it", relative, err)
	}
	if !bytes.Contains(source, []byte("//go:build")) {
		return taggedImporter{}, false, nil
	}

	file, err := parser.ParseFile(token.NewFileSet(), relative, source, parser.ImportsOnly|parser.ParseComments)
	if err != nil {
		return taggedImporter{}, false, fmt.Errorf("cannot tell which schema packages a tagged file links: %w; correct the file", err)
	}
	text, tagged := buildLine(file)
	if !tagged {
		return taggedImporter{}, false, nil
	}
	if ast.IsGenerated(file) {
		return taggedImporter{}, false, nil
	}

	importer := taggedImporter{file: relative}
	for _, spec := range file.Imports {
		if spec.Name == nil {
			continue
		}
		if spec.Name.Name != "_" {
			continue
		}
		target, unquoteErr := strconv.Unquote(spec.Path.Value)
		if unquoteErr != nil {
			return taggedImporter{}, false, fmt.Errorf("cannot read the import %s of %s: %w; correct the file", spec.Path.Value, relative, unquoteErr)
		}
		if slices.Contains(schemas, target) {
			importer.schemas = append(importer.schemas, target)
		}
	}
	if len(importer.schemas) == 0 {
		return taggedImporter{}, false, nil
	}

	importer.line, err = constraint.Parse(text)
	if err != nil {
		return taggedImporter{}, false, fmt.Errorf("cannot tell which builds link %s: its build line `%s` does not parse: %w; correct that line", relative, text, err)
	}

	return importer, true, nil
}

// buildLine answers the //go:build line of file. Go reads one only above the
// package clause, so the same text further down is no build line.
func buildLine(file *ast.File) (string, bool) {
	for _, group := range file.Comments {
		for _, comment := range group.List {
			if comment.Pos() > file.Package {
				return "", false
			}
			if constraint.IsGoBuild(comment.Text) {
				return comment.Text, true
			}
		}
	}

	return "", false
}
