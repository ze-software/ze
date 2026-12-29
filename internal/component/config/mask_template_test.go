// Design: docs/architecture/ssh/fixit-bcrypt-hash-credential.md -- the secrets inside a template
// Related: template_mask.go -- the mask and the guard under test

package config

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/redact"
)

const maskedTemplatePath = "bus.hub.template.edge.source"

func maskedTemplateWords() []string { return strings.Split(maskedTemplatePath, ".") }

// maskedTemplateTree answers the tree of a configuration whose template "edge"
// holds source.
func maskedTemplateTree(t *testing.T, schema *Schema, source string) *Tree {
	t.Helper()
	tree, err := NewParser(schema).Parse("bus { hub { template edge { source " + QuoteIfNeeded(source) + "; } } }")
	require.NoError(t, err)
	require.Equal(t, source, maskedTemplateSource(t, tree))
	return tree
}

func maskedTemplateSource(t *testing.T, tree *Tree) string {
	t.Helper()
	source, set := tree.GetContainer("bus").GetContainer("hub").GetList("template")["edge"].Get("source")
	require.True(t, set)
	return source
}

// maskTemplateFixture is a template with a hash, a $9$ text, a clear secret and
// a $9$ text in a comment.
func maskTemplateFixture(encoded string) string {
	return "# was " + encoded + " before\nsystem {\n\thost   {{.DeviceName}};\n\ttoken " + encoded +
		";\n\tpassword " + validBcryptHash + ";\n}\naccount amy first " + hiddenWord + ";\n"
}

// VALIDATES: AC-20. Each display hides the secrets of a template and keeps
// every other byte: the blanks, the comment, the placeholder and the lines.
// PREVENTS: a hash or a key readable by whoever may read the configuration.
// MUTATION: remove the MaskTemplateSources call from maskClone or from
// MaskSecretsInPlace.
func TestTemplateSourceMasked(t *testing.T) {
	schema := templateTestSchema()
	encoded := encodedTestSecret(t)
	source := maskTemplateFixture(encoded)
	const hidden = `"/* SECRET-DATA */"`
	want := "# was /* SECRET-DATA */ before\nsystem {\n\thost   {{.DeviceName}};\n\ttoken " + hidden +
		";\n\tpassword " + hidden + ";\n}\naccount amy first " + hidden + ";\n"

	tree := maskedTemplateTree(t, schema, source)
	require.Equal(t, want, maskedTemplateSource(t, MaskSecrets(tree, schema)))
	require.Equal(t, source, maskedTemplateSource(t, tree), "the mask changed the tree it was given")

	owned := tree.Clone()
	MaskSecretsInPlace(owned, schema)
	require.Equal(t, want, maskedTemplateSource(t, owned))
}

// VALIDATES: AC-20. A display hides each secret; the encoded mode keeps the $9$
// text and hides a hash and a clear value. A second mask changes nothing.
// PREVENTS: a mode that prints a clear secret, or a secret found only when the
// template passes its check.
// MUTATION: answer false from templateSecret.hiddenIn when mode is
// DisplayEncode, return source where readTemplateText answers unread, or drop
// the IsPasswordHash loop from hideEncodedWord.
func TestTemplateMaskModes(t *testing.T) {
	schema := templateTestSchema()
	encoded := encodedTestSecret(t)
	const hidden = `"/* SECRET-DATA */"`
	for _, tc := range []struct{ name, source, shown, encoded string }{
		{"empty", "", "", ""},
		{"no secret", "system { host  edge; }", "system { host  edge; }", "system { host  edge; }"},
		{"encoded", "system { token " + encoded + "; }", "system { token " + hidden + "; }", "system { token " + encoded + "; }"},
		{"clear", "system { token hunter2; }", "system { token " + hidden + "; }", "system { token " + hidden + "; }"},
		{"single quotes", "system { token 'hunter2'; }", "system { token '/* SECRET-DATA */'; }", "system { token '/* SECRET-DATA */'; }"},
		{"hash", "system { password " + validBcryptHash + "; }", "system { password " + hidden + "; }", "system { password " + hidden + "; }"},
		{"one-line entry", "account amy a hunter2;", "account amy a " + hidden + ";", "account amy a " + hidden + ";"},
		{"inline list", "route 1 key hunter2;", "route 1 key " + hidden + ";", "route 1 key " + hidden + ";"},
		{"deactivated", "system { inactive: token hunter2; }", "system { inactive: token " + hidden + "; }", "system { inactive: token " + hidden + "; }"},
		{"encoded text in another leaf", "system { contact " + encoded + "; }", "system { contact " + hidden + "; }", "system { contact " + encoded + "; }"},
		{"encoded text in a comment", "system { host a; } # " + encoded, "system { host a; } # /* SECRET-DATA */", "system { host a; } # " + encoded},
		{"hash in a comment", "system { host a; } # password=" + validBcryptHash + ", old", "system { host a; } # password=/* SECRET-DATA */, old", "system { host a; } # password=/* SECRET-DATA */, old"},
		{"hash that ends a sentence", "system { host a; } # " + validBcryptHash + ".", "system { host a; } # /* SECRET-DATA */.", "system { host a; } # /* SECRET-DATA */."},
		{"hash in another leaf", "system { contact " + validBcryptHash + "; }", "system { contact " + hidden + "; }", "system { contact " + hidden + "; }"},
		{"a dollar that starts no secret", "system { contact cost$5; } # $HOME", "system { contact cost$5; } # $HOME", "system { contact cost$5; } # $HOME"},
		{"unknown statement", "system { hunter2 x; }", SecretDataPlaceholder, SecretDataPlaceholder},
		{"text that does not end", "system { token hunter2", SecretDataPlaceholder, SecretDataPlaceholder},
		{"leaf that Ze never prints", "system { plaintext-password hunter2; }", SecretDataPlaceholder, SecretDataPlaceholder},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.shown, MaskTemplateSource(tc.source, schema, DisplayStrip))
			require.Equal(t, tc.shown, MaskTemplateSource(tc.source, schema, DisplayPlain))
			require.Equal(t, tc.encoded, MaskTemplateSource(tc.source, schema, DisplayEncode))
			require.Equal(t, tc.shown, MaskTemplateSource(tc.encoded, schema, DisplayStrip))
		})
	}

	lines := "system {\n\ttoken \"hunter2\nhunter2\";\n\thost a;\n}"
	require.Equal(t, strings.Count(lines, "\n"), strings.Count(MaskTemplateSource(lines, schema, DisplayStrip), "\n"))
	require.NotContains(t, MaskTemplateSource(lines, schema, DisplayStrip), hiddenWord)
	require.Equal(t, SecretDataPlaceholder, MaskTemplateSource("system { host a; }", nil, DisplayStrip))
}

// VALIDATES: AC-20. Only the leaf marked ze:config-template is masked.
// PREVENTS: a mask by the name "source" that hides the source of a NAT rule.
// MUTATION: remove the ConfigTemplate check from MaskTemplateSources.
func TestTemplateMaskOtherSourceLeaf(t *testing.T) {
	schema := templateTestSchema()
	schema.Define("nat", Container(Field("source", Leaf(TypeString))))
	tree := maskedTemplateTree(t, schema, "system { token hunter2; }")
	tree.GetOrCreateContainer("nat").Set("source", "192.0.2.1")

	masked := MaskSecrets(tree, schema)
	source, _ := masked.GetContainer("nat").Get("source")
	require.Equal(t, "192.0.2.1", source)
	require.NotContains(t, maskedTemplateSource(t, masked), hiddenWord)
	require.False(t, SecretKeys(schema)["source"])

	tree.GetContainer("nat").Set("source", SecretDataPlaceholder)
	require.NoError(t, RejectMaskedEdit(tree, schema), "the nat leaf holds no secret")
}

// VALIDATES: AC-25. An edit that holds a masked template is refused with the
// template, the line and the fix, in a deactivated template too. The stored text
// is accepted, and a load does not ask the guard.
// PREVENTS: a template copied from a display that replaces each secret with the
// placeholder.
// MUTATION: remove the RejectMaskedTemplateSources call from RejectMaskedEdit.
func TestTemplateMaskedEditRefused(t *testing.T) {
	schema := templateTestSchema()
	source := maskTemplateFixture(encodedTestSecret(t))
	require.NoError(t, RejectMaskedEdit(maskedTemplateTree(t, schema, source), schema))
	require.NoError(t, RejectMaskedEdit(nil, schema))
	require.NoError(t, RejectMaskedEdit(NewTree(), nil))

	for _, tc := range []struct{ name, source, line string }{
		{"display", "system {\n\ttoken \"/* SECRET-DATA */\";\n}", "line 2"},
		{"command record", "system {\n\thost a;\n\tpassword \"<redacted>\";\n}", "line 3"},
		{"comment", "system { host a; }\n# /* SECRET-DATA */", "line 2"},
		{"whole text", SecretDataPlaceholder, "line 1"},
		{"text that does not parse", "system {\n\thunter2 \"<redacted>\";\n}", "line 2"},
		{"the display of the fixture", MaskTemplateSource(source, schema, DisplayStrip), "line 1"},
		{"the encoded display of the fixture", MaskTemplateSource(source, schema, DisplayEncode), "line 5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := maskedTemplateTree(t, schema, tc.source)
			err := RejectMaskedEdit(tree, schema)
			require.ErrorContains(t, err, maskedTemplatePath+" ("+tc.line+" of the template)")
			require.ErrorContains(t, err, "fix: ")
			require.ErrorContains(t, err, "ze secret encode")
			require.ErrorContains(t, err, "a comment or holds no secret, remove the placeholder")
			require.NotContains(t, err.Error(), hiddenWord)
			require.NoError(t, RejectMaskedSecretLeaves(tree, schema), "a load asks this one")
		})
	}

	inactive, err := NewParser(schema).Parse(`bus { hub { inactive: template edge { source "system { token \"/* SECRET-DATA */\"; }"; } } }`)
	require.NoError(t, err)
	require.ErrorContains(t, RejectMaskedEdit(inactive, schema), maskedTemplatePath)

	ordinary := maskedTemplateTree(t, schema, `system { host "<redacted>"; }`)
	require.NoError(t, RejectMaskedEdit(ordinary, schema), "the host leaf holds no secret")
}

// VALIDATES: AC-20. The echo of a value, the record of a command and a refusal
// hold no secret of a template.
// PREVENTS: a secret in the command history, the audit log or an error line.
// MUTATION: remove ConfigTemplate from leafHidesLine, the template branch from
// DisplayValueAtPath, or the QuoteIfNeeded step from MaskSecretInMessage.
func TestTemplateSourceMaskedByPath(t *testing.T) {
	schema := templateTestSchema()
	encoded := encodedTestSecret(t)
	// %q escapes the no-break space, and the quoting of the configuration keeps it.
	source := "# a\u00a0note\n" + maskTemplateFixture(encoded)
	path := maskedTemplateWords()
	secretFree := func(text string) {
		t.Helper()
		for _, word := range []string{hiddenWord, encoded, validBcryptHash} {
			require.NotContains(t, text, word)
		}
	}

	echo := DisplayValueAtPath(schema, path, source)
	secretFree(echo)
	require.Contains(t, echo, "host   {{.DeviceName}};")

	require.Equal(t, "set bus hub template edge source "+redact.Placeholder,
		DisplayCommandWithSchema("set bus hub template edge source "+QuoteIfNeeded(source), nil, schema))
	require.Equal(t, "set source "+redact.Placeholder,
		DisplayCommandWithSchema("set source "+QuoteIfNeeded(source), path[:len(path)-1], schema))
	const removal = "delete bus hub template edge source"
	require.Equal(t, removal, DisplayCommandWithSchema(removal, nil, schema))

	message := "refused " + strconv.Quote(source) + "\n  fix: set source " + QuoteIfNeeded(source)
	shown := DisplayMessageAtPath(schema, path, message, source)
	secretFree(shown)
	require.Contains(t, shown, "refused ")
	require.Contains(t, shown, "fix: set source ")

	require.True(t, leafSubject(&LeafNode{Type: TypeString, ConfigTemplate: true}, path, "source", source).Secret)
	require.False(t, leafSubject(Leaf(TypeString), path, "source", source).Secret)
}

// VALIDATES: AC-20. A template with a change that the display hides is reported
// by its path, and a change that the display shows is not.
// PREVENTS: a commit preview that shows no difference while a key changes.
// MUTATION: remove the ConfigTemplate branch from changedSecretWalk, or the
// comparison of values from templateSecretChanged.
func TestTemplateChangedSecretReported(t *testing.T) {
	schema := templateTestSchema()
	before := encodedTestSecret(t)
	after, err := secret.Encode("another-test-value")
	require.NoError(t, err)
	text := func(host, key string) string { return "system {\n\thost " + host + ";\n\ttoken " + key + ";\n}" }
	reported := []string{maskedTemplatePath}
	for _, tc := range []struct {
		name, base, work string
		want             []string
	}{
		{"the same text", text("a", before), text("a", before), nil},
		{"a secret", text("a", before), text("a", after), reported},
		{"a visible value", text("a", before), text("b", before), nil},
		{"both", text("a", before), text("b", after), reported},
		{"a secret that was added", "system {\n\thost a;\n}", text("a", after), nil},
		{"a secret that was removed", text("a", before), "system {\n\thost a;\n}", nil},
		{"text that does not parse", "system { hunter2 x; }", "system { hunter2 y; }", reported},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, ChangedSecretPaths(
				maskedTemplateTree(t, schema, tc.base), maskedTemplateTree(t, schema, tc.work), schema))
		})
	}
}

// VALIDATES: AC-20. The copy that gNMI publishes, and the echo of a gNMI Set,
// keep the $9$ text of a template and hide the hash and the clear value. The
// tree that was given keeps its text.
// PREVENTS: a hash on gNMI, and a running configuration that loses its secrets
// because a client read it.
// MUTATION: remove MaskTemplateSources from EncodeSecrets, its Clone, or the
// ConfigTemplate branch from SecretValueAtPath.
func TestGNMITemplateSource(t *testing.T) {
	schema := templateTestSchema()
	encoded := encodedTestSecret(t)
	source := maskTemplateFixture(encoded)
	want := MaskTemplateSource(source, schema, DisplayEncode)
	require.Equal(t, 2, strings.Count(want, encoded))
	require.NotContains(t, want, hiddenWord)
	require.NotContains(t, want, validBcryptHash)

	require.Equal(t, want, SecretValueAtPath(schema, maskedTemplateWords(), source))

	for _, otherSecret := range []bool{false, true} {
		tree := maskedTemplateTree(t, schema, source)
		if otherSecret {
			tree.GetOrCreateContainer("system").Set("token", hiddenWord)
		}
		published := EncodeSecrets(tree, schema)
		require.Equal(t, want, maskedTemplateSource(t, published), "another secret: %t", otherSecret)
		require.Equal(t, source, maskedTemplateSource(t, tree), "another secret: %t", otherSecret)
	}
}

// VALIDATES: AC-23. VisitTemplateSources finds a template in a lowered map by
// its place, in a deactivated block too, and gives its path as DiffMaps does.
// PREVENTS: a surface that holds a map showing the secrets of a template, or
// hiding the source address of a NAT rule.
// MUTATION: visit each leaf, not only the one with ConfigTemplate, or drop the
// list arm of visitTemplateLeaves.
func TestVisitTemplateSources(t *testing.T) {
	schema := templateTestSchema()
	schema.Define("nat", Container(Field("source", Leaf(TypeString))))
	tree := maskedTemplateTree(t, schema, "system { token hunter2; }")
	tree.GetOrCreateContainer("nat").Set("source", "192.0.2.1")
	lowered := tree.ToMap()

	var paths []string
	VisitTemplateSources(lowered, schema, func(holder map[string]any, name, path string) {
		paths = append(paths, path)
		holder[name] = MaskTemplateValue(holder[name], schema)
	})
	require.Equal(t, []string{"bus/hub/template/edge/source"}, paths)
	shown := fmt.Sprint(lowered)
	require.NotContains(t, shown, hiddenWord)
	require.Contains(t, shown, "192.0.2.1")
	require.Contains(t, shown, "system { token")

	require.Panics(t, func() { VisitTemplateSources(lowered, nil, func(map[string]any, string, string) {}) })

	inactive, err := NewParser(schema).Parse(`bus { hub { inactive: template edge { source "system { token hunter2; }"; } } }`)
	require.NoError(t, err)
	lowered, paths = inactive.ToMap(), nil
	require.Contains(t, fmt.Sprint(lowered), hiddenWord, "the lowered map lost the deactivated template")
	VisitTemplateSources(lowered, schema, func(holder map[string]any, name, path string) {
		paths = append(paths, path)
		holder[name] = MaskTemplateValue(holder[name], schema)
	})
	require.Equal(t, []string{"bus/hub/template/edge/source"}, paths)
	require.NotContains(t, fmt.Sprint(lowered), hiddenWord)
}

// VALIDATES: AC-23. The schema build refuses a template leaf below the
// top-level bgp block, and accepts one below the bgp block of an instance.
// PREVENTS: a template whose secrets `ze config dump` and `ze config diff`
// print, because both show the bgp block resolved.
// MUTATION: remove the bgpBlockRoot check from yangToNodeOfAnyOS, or compare
// another segment of the path than the first.
func TestTemplateLeafBelowBGPRefused(t *testing.T) {
	leaf := &model.Node{
		Kind: model.NodeLeaf, Name: "source", Type: &model.Type{Kind: model.TypeString},
		Extensions: []model.Extension{{Name: model.QualifiedName{Module: "ze-extensions", Local: "config-template"}}},
	}
	for _, path := range []string{"bgp/source", "bgp/peer/source"} {
		var refusing schemaBuilder
		refusing.yangToNode(yang.NodeCursor(leaf), path)
		require.ErrorContains(t, refusing.err(), "at "+path+": ze:config-template is not supported below bgp")
	}
	for _, path := range []string{"network/instance/bgp/source", "bgp-hub/source"} {
		var accepting schemaBuilder
		accepting.yangToNode(yang.NodeCursor(leaf), path)
		require.NoError(t, accepting.err(), path)
	}
}

// VALIDATES: AC-23. A changed template hides its secrets on both sides, and
// says that a secret changed only when the two texts do not show it.
// PREVENTS: a comparison that shows two equal texts and no reason.
// MUTATION: set SecretChanged to false, or to true, in MaskTemplatePair, or
// remove the comparison of located from templateSecretChanged.
func TestMaskTemplatePair(t *testing.T) {
	schema := templateTestSchema()
	const masked = `system { host a; token "/* SECRET-DATA */"; }`
	for _, tc := range []struct {
		name     string
		old, new any
		want     DiffPair
	}{
		{"secret", "system { host a; token hunter2; }", "system { host a; token other-word; }",
			DiffPair{Old: masked, New: masked, SecretChanged: true}},
		{"visible word", "system { host b; token hunter2; }", "system { host a; token hunter2; }",
			DiffPair{Old: strings.Replace(masked, "host a", "host b", 1), New: masked}},
		{"no text on one side", 7, "system { host a; token hunter2; }",
			DiffPair{Old: SecretDataPlaceholder, New: masked, SecretChanged: true}},
		{"one side does not parse", "system { host a; token hunter2;", "system { host a; token hunter2; }",
			DiffPair{Old: SecretDataPlaceholder, New: masked, SecretChanged: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, MaskTemplatePair(DiffPair{Old: tc.old, New: tc.new}, schema))
		})
	}
}

// VALIDATES: AC-23. MaskBcrypt hides the secrets of a template as the mode of
// the display says.
// PREVENTS: a dump for another person that holds a $9$ text, which anybody can
// decode.
// MUTATION: pass DisplayEncode to maskClone in MaskBcrypt, whatever the mode.
func TestMaskBcryptTemplateMode(t *testing.T) {
	schema := templateTestSchema()
	encoded := encodedTestSecret(t)
	tree := maskedTemplateTree(t, schema, maskTemplateFixture(encoded))

	kept := maskedTemplateSource(t, MaskBcrypt(tree, schema, DisplayEncode))
	require.Contains(t, kept, "token "+encoded)
	require.NotContains(t, kept, validBcryptHash)
	require.NotContains(t, kept, hiddenWord)

	stripped := maskedTemplateSource(t, MaskBcrypt(tree, schema, DisplayStrip))
	require.NotContains(t, stripped, encoded)
	require.NotContains(t, stripped, validBcryptHash)
	require.Contains(t, stripped, "{{.DeviceName}}")
}

// VALIDATES: AC-20. Each printer of a stored configuration writes the text of a
// template so that it reads back byte for byte.
// PREVENTS: a commit that stores the placeholder in place of a secret.
// MUTATION: call EncodeSecrets in place of encodedForPrint in one printer.
func TestTemplateSourcePrintedAsStored(t *testing.T) {
	schema := templateTestSchema()
	source := maskTemplateFixture(encodedTestSecret(t))
	for _, otherSecret := range []bool{false, true} {
		tree := maskedTemplateTree(t, schema, source)
		if otherSecret {
			tree.GetOrCreateContainer("system").Set("token", hiddenWord)
		}
		read, err := NewParser(schema).Parse(Serialize(tree, schema))
		require.NoError(t, err)
		require.Equal(t, source, maskedTemplateSource(t, read))

		read, err = NewSetParser(schema).Parse(SerializeSet(tree, schema))
		require.NoError(t, err)
		require.Equal(t, source, maskedTemplateSource(t, read))

		read, _, err = NewSetParser(schema).ParseWithMeta(SerializeSetWithMeta(tree, NewMetaTree(), schema))
		require.NoError(t, err)
		require.Equal(t, source, maskedTemplateSource(t, read))
	}
}

// VALIDATES: multiset secret count in holdEverySecret, all-$ hash scanning in
// hideEncodedWord, and ordered secret comparison when secrets swap between leaves.
func TestTemplateSecretsDuplicateCountAndSwapAndMultiDollar(t *testing.T) {
	schema := templateTestSchema()
	encoded := encodedTestSecret(t)

	// Two leaves with identical secrets require two recorded token entries.
	tree, err := NewParser(schema).Parse("system { token " + encoded + "; contact " + encoded + "; }")
	require.NoError(t, err)
	single := &templateSecrets{at: map[int]templateSecret{10: {value: "a-test-value", encoded: true}}}
	// Add a second Sensitive leaf onto a cloned test schema where both hold the same secret.
	dupLeaf := &LeafNode{Type: TypeString, Sensitive: true}
	dupSchema := NewSchema()
	dupSchema.Define("system", Container(Field("token", dupLeaf), Field("contact", dupLeaf)))
	dupTree, err := NewParser(dupSchema).Parse("system { token " + encoded + "; contact " + encoded + "; }")
	require.NoError(t, err)
	require.False(t, single.holdEverySecret(dupTree, dupSchema))
	_ = tree

	// Multi-$ prefix before a bcrypt hash must still redact the hash.
	prefixedHash := "system { host a; } # tag$prefix" + validBcryptHash + " done"
	masked := MaskTemplateSource(prefixedHash, schema, DisplayStrip)
	require.NotContains(t, masked, validBcryptHash)
	require.Contains(t, masked, "tag$prefix"+SecretDataPlaceholder+" done")

	// Swapping two different secrets across two leaves while another leaf changes
	// must report SecretChanged == true.
	enc2, err := secret.Encode("second-secret")
	require.NoError(t, err)
	swapSchema := NewSchema()
	swapSchema.Define("system", Container(
		Field("host", Leaf(TypeString)),
		Field("a", &LeafNode{Type: TypeString, Sensitive: true}),
		Field("b", &LeafNode{Type: TypeString, Sensitive: true}),
	))
	baseSwap := "system { host one; a " + encoded + "; b " + enc2 + "; }"
	workSwap := "system { host two; a " + enc2 + "; b " + encoded + "; }"
	pair := MaskTemplatePair(DiffPair{Old: baseSwap, New: workSwap}, swapSchema)
	require.True(t, pair.SecretChanged, "swapping two secrets must report SecretChanged")
}
