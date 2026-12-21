// Design: docs/architecture/core-design.md -- registrations declare the values a registry holds
// Related: enumeration.go -- package-local values supplied to a registrar

package archenumeration

import (
	"path/filepath"
	"slices"
	"testing"
)

// registrationValueFindings drives the real package walk over a synthetic
// registry, so each case isolates declaration tracking from the live corpus.
func registrationValueFindings(t *testing.T, fixture string, corpus Corpus) Findings {
	t.Helper()
	found, err := Check(filepath.Join("testdata", fixture), []string{"."}, []Corpus{corpus}, 0)
	if err != nil {
		t.Fatalf("walk %s: %v", fixture, err)
	}
	return found
}

// registrationValueCorpus holds the diagnostic keys the fixture declares.
func registrationValueCorpus() Corpus {
	return Corpus{
		Name:         "diagnostic codes",
		WrittenWhole: true,
		Groups: []Group{{Name: "diagnostic codes", Keys: []string{
			"doctor-probe-first", "doctor-probe-second", "doctor-probe-extra",
		}}},
	}
}

// TestNamedRegistrationTablesDeclareTheirConstants follows a table registered
// from another file while keeping mixed const blocks and unrelated copies visible.
func TestNamedRegistrationTablesDeclareTheirConstants(t *testing.T) {
	found := registrationValueFindings(t, "registration-named-values", registrationValueCorpus())
	if len(found) != 2 {
		t.Fatalf("want the mixed block and unrelated copy only, got:\n%s", found.Text())
	}
	want := map[string]bool{"registeredExtra": false, "unrelatedCopy": false}
	for _, finding := range found {
		if finding.Kind != KindLiteral {
			t.Fatalf("want a literal finding, got %+v", finding)
		}
		if finding.Corpus != "diagnostic codes" {
			t.Fatalf("want diagnostic codes, got %+v", finding)
		}
		if _, exists := want[finding.Symbol]; !exists {
			t.Fatalf("the registered declaration was reported: %+v", finding)
		}
		if want[finding.Symbol] {
			t.Fatalf("the copy was reported twice: %+v", finding)
		}
		want[finding.Symbol] = true
	}
}

// TestAnUnrelatedConstantKeepsTheRegisteredCredit
//
// VALIDATES: a registered constant is a declaration whatever stands beside it
// in its const block.
// PREVENTS: one unregistered text constant in a package's block of doctor codes
// reporting every code of the block as a copy of the registry it feeds.
func TestAnUnrelatedConstantKeepsTheRegisteredCredit(t *testing.T) {
	found := registrationValueFindings(t, "registration-beside-unrelated-constant", registrationValueCorpus())
	if len(found) != 0 {
		t.Fatalf("want no finding, got:\n%s", found.Text())
	}
}

// TestAppendedRegistrationTablesDeclareTheirConstants follows an explicit
// declaring table's appended input without excusing a second table beside it.
func TestAppendedRegistrationTablesDeclareTheirConstants(t *testing.T) {
	corpus := registrationValueCorpus()
	corpus.Declarations = []Declaration{{Package: ".", Symbol: "builtinCodes"}}
	found := registrationValueFindings(t, "registration-appended-values", corpus)
	wantOneCopy(t, found, "diagnostic codes", "unrelatedCopy")
}

// TestShadowedRegistrationTablesLeavePackageCopiesVisible prevents a local
// registration table from lending declaration status to a same-named package value.
func TestShadowedRegistrationTablesLeavePackageCopiesVisible(t *testing.T) {
	found := registrationValueFindings(t, "registration-shadowed-values", registrationValueCorpus())
	wantOneCopy(t, found, "diagnostic codes", "codeFirst")
}

// TestRegisteredComposedKeysRemainCopies keeps joined family keys reportable:
// a registrar's composed-key corpus never takes those constants as its declaration.
func TestRegisteredComposedKeysRemainCopies(t *testing.T) {
	corpus := Corpus{
		Name: "family names",
		Groups: []Group{{Name: "family names", Keys: []string{
			"ipv4/unicast", "ipv6/unicast",
		}}},
	}
	found := registrationValueFindings(t, "registration-composed-values", corpus)
	wantOneCopy(t, found, "family names", "familyFirst")
}

// TestNamedAndAppendedComposedKeysRemainCopies keeps the WrittenWhole boundary
// on the same named-table and append paths used by diagnostic registrations.
func TestNamedAndAppendedComposedKeysRemainCopies(t *testing.T) {
	for _, fixture := range []string{"registration-composed-named-values", "registration-composed-appended-values"} {
		t.Run(fixture, func(t *testing.T) {
			corpus := Corpus{
				Name: "family names",
				Groups: []Group{{Name: "family names", Keys: []string{
					"ipv4/unicast", "ipv6/unicast",
				}}},
			}
			if fixture == "registration-composed-appended-values" {
				corpus.Declarations = []Declaration{{Package: ".", Symbol: "builtinFamilies"}}
			}
			found := registrationValueFindings(t, fixture, corpus)
			wantOneCopy(t, found, "family names", "familyFirst")
		})
	}
}

// TestRegistrationTableAliasesReachOnlyTheirDeclaration follows two package
// aliases to the table supplied to the registrar while retaining an unrelated copy.
func TestRegistrationTableAliasesReachOnlyTheirDeclaration(t *testing.T) {
	found := registrationValueFindings(t, "registration-aliased-values", registrationValueCorpus())
	wantOneCopy(t, found, "diagnostic codes", "unrelatedCopy")
}

// TestRegistrationAliasCyclesLeaveCopiesVisible makes the parser-only walk
// terminate on an initializer cycle while still reporting an unrelated copy.
func TestRegistrationAliasCyclesLeaveCopiesVisible(t *testing.T) {
	found := registrationValueFindings(t, "registration-cyclic-values", registrationValueCorpus())
	wantOneCopy(t, found, "diagnostic codes", "unrelatedCopy")
}

// TestLocalConstRegistrationDoesNotDeclarePackageCopies keeps local constant
// identities separate from equal-named package constants through local aliases.
func TestLocalConstRegistrationDoesNotDeclarePackageCopies(t *testing.T) {
	found := registrationValueFindings(t, "registration-local-const-values", registrationValueCorpus())
	wantOneCopy(t, found, "diagnostic codes", "codeFirst")
}

// TestRegistrationTableWritesKeepObsoleteDeclarationsVisible rejects credit
// from an initializer replaced through its variable, an element, or an alias field.
func TestRegistrationTableWritesKeepObsoleteDeclarationsVisible(t *testing.T) {
	for _, fixture := range []string{
		"registration-overwritten-values",
		"registration-index-written-values",
		"registration-alias-field-written-values",
	} {
		t.Run(fixture, func(t *testing.T) {
			found := registrationValueFindings(t, fixture, registrationValueCorpus())
			wantOneCopy(t, found, "diagnostic codes", "codeFirst")
		})
	}
}

// TestRegistrationTableWritesDoNotInvalidateUnrelatedDeclarations keeps a
// separate table registered even when a mutated table shares its constant values.
func TestRegistrationTableWritesDoNotInvalidateUnrelatedDeclarations(t *testing.T) {
	found := registrationValueFindings(t, "registration-unrelated-written-values", registrationValueCorpus())
	wantOneCopy(t, found, "diagnostic codes", "unrelatedCopy")
}

// TestNamedMapDeclarationsKeepTheirRegisteredKeys follows named and aliased
// map types while retaining an unrelated copy of the same registry keys.
func TestNamedMapDeclarationsKeepTheirRegisteredKeys(t *testing.T) {
	for _, fixture := range []string{"registration-named-map-values", "registration-aliased-map-values"} {
		t.Run(fixture, func(t *testing.T) {
			corpus := registrationValueCorpus()
			corpus.Declarations = []Declaration{{Package: ".", Symbol: "builtinCodes"}}
			found := registrationValueFindings(t, fixture, corpus)
			wantOneCopy(t, found, "diagnostic codes", "unrelatedCopy")
		})
	}
}

// TestStructFieldKeysDoNotDeclarePackageConstants keeps field names distinct
// from package constants when a declaring table uses a named or aliased struct.
func TestStructFieldKeysDoNotDeclarePackageConstants(t *testing.T) {
	for _, fixture := range []string{"registration-named-struct-values", "registration-aliased-struct-values"} {
		t.Run(fixture, func(t *testing.T) {
			corpus := registrationValueCorpus()
			corpus.Declarations = []Declaration{{Package: ".", Symbol: "builtinCodes"}}
			found := registrationValueFindings(t, fixture, corpus)
			wantOneCopy(t, found, "diagnostic codes", "codeFirst")
		})
	}
}

// TestBlankRegistrationReadsKeepTheirDeclaration keeps direct and len reads
// distinct from writes when their result is deliberately discarded.
func TestBlankRegistrationReadsKeepTheirDeclaration(t *testing.T) {
	for _, fixture := range []string{"registration-blank-read-values", "registration-blank-len-values"} {
		t.Run(fixture, func(t *testing.T) {
			found := registrationValueFindings(t, fixture, registrationValueCorpus())
			wantOneCopy(t, found, "diagnostic codes", "unrelatedCopy")
		})
	}
}

// TestAMeasuredTableKeepsItsDeclaration
//
// VALIDATES: a list sized with len(table) and then appended to is not a write
// to the table, so the constants the declaring map is keyed on stay credited.
// PREVENTS: command.Verbs losing its declaration because VerbList builds a
// sorted list of its keys, which reported the thirteen verb constants as a
// copy of the registry they feed. A package function named len can return its
// argument, so the second fixture keeps its constants reported.
func TestAMeasuredTableKeepsItsDeclaration(t *testing.T) {
	corpus := registrationValueCorpus()
	corpus.Declarations = []Declaration{{Package: ".", Symbol: "builtinCodes"}}
	measured := registrationValueFindings(t, "registration-measured-values", corpus)
	wantOneCopy(t, measured, "diagnostic codes", "unrelatedCopy")

	shadowed := registrationValueFindings(t, "registration-shadowed-len-values", corpus)
	wantOneCopy(t, shadowed, "diagnostic codes", "codeFirst")
}

// TestAnImportWithNoAliasKeepsTheBuiltins
//
// VALIDATES: len and append are the builtins in a file whose import carries no
// alias, so a measured table and an appended one keep their declaration.
// PREVENTS: the credit working in a file with no import and nowhere else, which
// left command/verbs.go reported. A dot import can supply a len, so the last
// fixture keeps its constants reported.
func TestAnImportWithNoAliasKeepsTheBuiltins(t *testing.T) {
	declared := registrationValueCorpus()
	declared.Declarations = []Declaration{{Package: ".", Symbol: "builtinCodes"}}
	wantOneCopy(t, registrationValueFindings(t, "registration-measured-import-values", declared),
		"diagnostic codes", "unrelatedCopy")
	wantOneCopy(t, registrationValueFindings(t, "registration-appended-import-values", registrationValueCorpus()),
		"diagnostic codes", "unrelatedCopy")
	wantOneCopy(t, registrationValueFindings(t, "registration-measured-dot-import-values", declared),
		"diagnostic codes", "codeFirst")
}

// TestAConstantAnotherPackageRegistersIsDeclared
//
// VALIDATES: a constant one package declares and another registers is the
// declaration, through an alias and through the name the package declares.
// PREVENTS: the leaf two packages share their codes in being reported as a copy
// of the registry it feeds. The second const block and the table beside it are
// registered by nobody, so both stay reported.
func TestAConstantAnotherPackageRegistersIsDeclared(t *testing.T) {
	found := registrationValueFindings(t, "registration-handed-values", registrationValueCorpus())
	var symbols []string
	for _, finding := range found {
		if finding.Kind != KindLiteral {
			t.Fatalf("want literal findings only, got %+v", finding)
		}
		symbols = append(symbols, finding.Symbol)
	}
	slices.Sort(symbols)
	if want := []string{"copyFirst", "unrelatedCopy"}; !slices.Equal(symbols, want) {
		t.Fatalf("the findings name %v, want %v:\n%s", symbols, want, found.Text())
	}

	renamed := registrationValueFindings(t, "registration-handed-renamed-values", registrationValueCorpus())
	if len(renamed) != 0 {
		t.Fatalf("want no finding for a renamed package, got:\n%s", renamed.Text())
	}
}

// TestAConstantAnotherPackageOnlyReadsStaysACopy withholds the credit from a
// plain read, from a field of a local that shadows the import, and from a
// constant of another module that has the same name.
func TestAConstantAnotherPackageOnlyReadsStaysACopy(t *testing.T) {
	found := registrationValueFindings(t, "registration-handed-unregistered-values", registrationValueCorpus())
	wantOneCopy(t, found, "diagnostic codes", "First")
}

// TestAListRegisteredByNameIsDeclared
//
// VALIDATES: a list a registration names through a package variable gets the
// credit the same list gets written inside it, and a later write of another
// field of the registration does not withdraw it.
// PREVENTS: a plugin that names its dependencies once, for the registry and for
// Stage 1, being told to derive them from the registry they enter. A list
// written through the registration, and a list inside a function the table
// holds, are not what the registrar is given by name, so both stay reported.
func TestAListRegisteredByNameIsDeclared(t *testing.T) {
	corpus := registrationValueCorpus()
	wantOneCopy(t, registrationValueFindings(t, "registration-listed-values", corpus),
		"diagnostic codes", "unrelatedCopy")
	wantOneCopy(t, registrationValueFindings(t, "registration-listed-written-values", corpus),
		"diagnostic codes", "probeCodes")

	inside := registrationValueFindings(t, "registration-listed-closure-values", corpus)
	wantOneCopy(t, inside, "diagnostic codes", "checks")
	if inside[0].Line != 7 {
		t.Errorf("the finding stands on line %d, want the list inside the function on line 7", inside[0].Line)
	}
}

// wantLiteralsAt asserts the whole answer: one literal finding for each place
// in want, spelled `<file>:<line> <symbol>` in file and line order, and no
// other finding.
func wantLiteralsAt(t *testing.T, found Findings, want ...string) {
	t.Helper()
	places := make([]string, 0, len(found))
	for _, finding := range found {
		if finding.Kind != KindLiteral {
			t.Fatalf("want literal findings only, got %+v", finding)
		}
		places = append(places, markerKey(finding.File, finding.Line)+" "+finding.Symbol)
	}
	if !slices.Equal(places, want) {
		t.Fatalf("the findings stand at %q, want %q:\n%s", places, want, found.Text())
	}
}

// TestAMapReadByKeyIsDeclared
//
// VALIDATES: a package map whose entries reach the registrar one key at a time
// is the declaration of what they hold, and the list beside it stays reported.
// PREVENTS: the doctor codes of the nft table families being reported as a copy
// of the registry `MustRegisterOption(tableFamilyOptions[family])` feeds.
func TestAMapReadByKeyIsDeclared(t *testing.T) {
	found := registrationValueFindings(t, "registration-keyed-values", registrationValueCorpus())
	wantLiteralsAt(t, found, "codes.go:9 unrelatedCopy")
}

// TestAWrittenMapReadByKeyStaysReported
//
// VALIDATES: the same map stays reported once the package writes to it, by an
// assignment to an entry or by the builtin delete, clear or copy.
// PREVENTS: a table crediting the values its literal spells when the registrar
// is handed others.
func TestAWrittenMapReadByKeyStaysReported(t *testing.T) {
	assigned := registrationValueFindings(t, "registration-keyed-written-values", registrationValueCorpus())
	wantLiteralsAt(t, assigned, "codes.go:4 codeTable", "codes.go:8 unrelatedCopy")

	builtin := registrationValueFindings(t, "registration-keyed-builtin-written-values", registrationValueCorpus())
	wantLiteralsAt(t, builtin,
		"codes.go:6 removedCodes", "codes.go:10 clearedCodes", "codes.go:14 overwrittenCodes")
}

// TestShadowedLocalWritesKeepPackageDeclarations mutates only a local table,
// then registers the same-named package table and retains an unrelated copy.
func TestShadowedLocalWritesKeepPackageDeclarations(t *testing.T) {
	found := registrationValueFindings(t, "registration-shadowed-written-values", registrationValueCorpus())
	wantOneCopy(t, found, "diagnostic codes", "unrelatedCopy")
}

// TestInitializerFunctionsInvalidateWrittenDeclarations catches a package
// initializer that replaces the table before a later init registers its entries.
func TestInitializerFunctionsInvalidateWrittenDeclarations(t *testing.T) {
	found := registrationValueFindings(t, "registration-initializer-written-values", registrationValueCorpus())
	wantOneCopy(t, found, "diagnostic codes", "codeFirst")
}

// TestUnregisteredShadowedLocalsDoNotDeclarePackageConstants keeps an unused
// local literal distinct from a same-named local passed to a registrar later.
func TestUnregisteredShadowedLocalsDoNotDeclarePackageConstants(t *testing.T) {
	found := registrationValueFindings(t, "registration-unregistered-shadow-values", registrationValueCorpus())
	wantOneCopy(t, found, "diagnostic codes", "codeFirst")
}

// TestOverwrittenLocalLiteralsDoNotDeclarePackageConstants prevents an old
// literal from bypassing the written binding that reaches the registrar.
func TestOverwrittenLocalLiteralsDoNotDeclarePackageConstants(t *testing.T) {
	found := registrationValueFindings(t, "registration-overwritten-local-values", registrationValueCorpus())
	wantOneCopy(t, found, "diagnostic codes", "codeFirst")
}

// TestOpaqueRegistrationInputsKeepCopiesVisible withholds declaration credit
// from unknown calls, selectors and a package function shadowing builtin append.
func TestOpaqueRegistrationInputsKeepCopiesVisible(t *testing.T) {
	for _, fixture := range []string{
		"registration-opaque-call-values",
		"registration-opaque-selector-values",
		"registration-shadowed-append-values",
	} {
		t.Run(fixture, func(t *testing.T) {
			found := registrationValueFindings(t, fixture, registrationValueCorpus())
			wantOneCopy(t, found, "diagnostic codes", "codeFirst")
		})
	}
}
