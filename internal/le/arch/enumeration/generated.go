// Design: docs/architecture/plugin/feature-gates.md -- derived plugin tables retain their source declarations
// Design: docs/architecture/config/yang-config-design.md -- compiled YANG files are the schema itself
// Related: actions.go -- the native producer checks supply the proofs before the walk

package archenumeration

import (
	"errors"
	pathpkg "path"
	"slices"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/plugin/gatedtable"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

// verifiedPluginCorpora admits only the four tables whose complete source the
// gated-table check reproduced from committed declarations. It exempts no other
// symbol in their file or package. The live registry cannot replace these
// tables: a stripped build must still identify plugins that it does not link.
//
// The proof holds for every corpus, not the plugin names alone. No one writes a
// row of these tables, so a set of their keys that covers a YANG enumeration
// (the roots bfd, bgp and l2tp are also the protocols of `show capture raw`) is
// a coincidence nobody could repair or mark in a file the generator rewrites.
func verifiedPluginCorpora(corpora []Corpus, proof gatedtable.CheckReport) ([]Corpus, error) {
	if proof.Reason != "" {
		return nil, errors.New(proof.Text())
	}
	if proof.File == "" {
		return nil, errors.New("enumeration: the gated-table check named no verified file; correct plugin gated-table check before running arch enumeration check")
	}
	if !slices.ContainsFunc(corpora, func(corpus Corpus) bool { return corpus.Name == pluginNamesCorpus }) {
		return nil, errors.New("enumeration: the plugin-name corpus is absent; restore registry.All() in readCorpora before running arch enumeration check")
	}
	out := slices.Clone(corpora)
	for i := range out {
		declarations := slices.Clone(out[i].Declarations)
		for _, symbol := range []string{"gatedPluginTags", "gatedConfigRoots", "gatedDataPlaneWriters", "gatedAddedNodes"} {
			declarations = append(declarations, Declaration{Package: pathpkg.Dir(proof.File), Symbol: symbol})
		}
		out[i].Declarations = declarations
	}
	return out, nil
}

// verifiedYANGGlue answers the compiled YANG files of the checkout, by
// repository-relative path, once their producer check proved every byte against
// the .yang sources and the compiler they were generated from.
//
// Each of those files IS the schema the YANG corpus is read from, so judged
// like hand-written Go, every enumeration it holds reads as a copy of itself.
// The proof is required rather than the file name believed: a file that carries
// the generated name and header and is absent from the manifest, or was edited
// after it was generated, refuses the run.
func verifiedYANGGlue(tree string) (map[string]bool, error) {
	inputs, refusal := yangglue.CheckDaemonYANGInputs(tree)
	if refusal != nil {
		return nil, refusal
	}
	if len(inputs.Artifacts) == 0 {
		return nil, opererr.New("arch enumeration check found no compiled YANG file to verify",
			"the model it compares Go literals with is generated from those files",
			"./le yang glue update")
	}
	glue := make(map[string]bool, len(inputs.Artifacts))
	for _, artifact := range inputs.Artifacts {
		glue[artifact] = true
	}
	return glue, nil
}
