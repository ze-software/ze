// Detail: completer.go -- mergeAugmentedEntries, mergeDescriptions

package cli

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// helpEntry answers one declaration of a node: a container carrying its own
// description (the long explanation) and one child, which is the shape a
// plugin module writes when it attaches leaves to a node another module also
// declares. The ze:help summary is the same on every declaration, so the test
// can check that one sentence written twice is shown once.
func helpEntry(help, child string) *model.Node {
	const name = "interface"
	return &model.Node{
		Name:        name,
		Description: help,
		Extensions:  []model.Extension{yang.MakeHelpExtension("An interface.")},
		Children:    []*model.Node{{Name: child}},
	}
}

// TestMergeKeepsEveryDeclarationsHelp checks that a node several modules
// declare keeps every module's explanation. The goal is the operator's ? box:
// before this, the merged entry took its whole extension list from the first
// input, so the help of every later module was unreachable and the winner was
// decided by the alphabetical order of the module names.
func TestMergeKeepsEveryDeclarationsHelp(t *testing.T) {
	first := helpEntry("What an interface is.", "backend")
	second := helpEntry("What the QoS plugin attaches here.", "class-of-service")

	merged := mergeAugmentedEntries([]*model.Node{first, second})
	help := entryDescription(merged)

	if !strings.Contains(help, "What an interface is.") {
		t.Errorf("merged help lost the first declaration: %q", help)
	}
	if !strings.Contains(help, "What the QoS plugin attaches here.") {
		t.Errorf("merged help lost the second declaration: %q", help)
	}
	if merged.Child("backend") == nil {
		t.Error("merged entry lost the first declaration's child")
	}
	if merged.Child("class-of-service") == nil {
		t.Error("merged entry lost the second declaration's child")
	}
	if got := entryDescription(first); got != "What an interface is." {
		t.Errorf("the input entry was mutated: %q", got)
	}
	if got := yang.GetHelpExtension(merged.Extensions); got != "An interface." {
		t.Errorf("merged summary = %q, want the one summary both declarations carry", got)
	}
}

// TestMergeRepeatsNoHelpTwice checks the case where two modules carry the same
// sentence, which happens where one module copied the other's wording. The
// operator reads it once.
func TestMergeRepeatsNoHelpTwice(t *testing.T) {
	same := "One sentence, written twice."
	merged := mergeAugmentedEntries([]*model.Node{
		helpEntry(same, "backend"),
		helpEntry(same, "class-of-service"),
	})

	if got := entryDescription(merged); got != same {
		t.Errorf("help = %q, want the sentence once", got)
	}
}

// TestMergeLeavesASingleDeclarationAlone checks that a node only one module
// declares keeps the entry the loader parsed, rather than a copy.
func TestMergeLeavesASingleDeclarationAlone(t *testing.T) {
	only := helpEntry("The only explanation.", "backend")

	if merged := mergeAugmentedEntries([]*model.Node{only}); merged != only {
		t.Error("a single declaration was wrapped rather than returned unchanged")
	}
}

// TestMergeKeepsTheHelpOfTheDeclarationThatCarriesOne checks the common shape:
// one module writes the prose and another declares the node to attach a leaf.
// The silent declaration must not erase the written one, whichever order the
// module names sort in.
func TestMergeKeepsTheHelpOfTheDeclarationThatCarriesOne(t *testing.T) {
	silent := &model.Node{Name: "interface", Children: []*model.Node{{Name: "class-of-service"}}}
	written := helpEntry("The explanation the operator needs.", "backend")

	merged := mergeAugmentedEntries([]*model.Node{silent, written})
	if got := entryDescription(merged); got != "The explanation the operator needs." {
		t.Errorf("help = %q, want the written explanation", got)
	}
}

// VALIDATES: Merging schema branches keeps each distinct summary in order.
// PREVENTS: A silent branch erasing help or duplicate text repeating it.
func TestMergeAugmentedEntriesPreservesSummaries(t *testing.T) {
	const first = "What the plugin attaches here."
	const second = "What the node itself is."
	const joined = first + " " + second
	for _, tc := range []struct {
		name      string
		summaries []string
		want      string
	}{
		{"distinct summaries", []string{first, second}, joined},
		{"first declaration is silent", []string{"", second}, second},
		{"repeated later summary", []string{first, second, second}, joined},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var entries []*model.Node
			for _, text := range tc.summaries {
				entry := &model.Node{Name: "interface"}
				if text != "" {
					entry.Extensions = []model.Extension{yang.MakeHelpExtension(text)}
				}
				entries = append(entries, entry)
			}
			merged := mergeAugmentedEntries(entries)
			if got := (&Completer{}).entryShortHelp(merged); got != tc.want {
				t.Errorf("merged summary = %q, want %q", got, tc.want)
			}
		})
	}
}
