// VALIDATES: MustRegisterDeletedLeaf causes hierarchical and set parsers to
// refuse a removed leaf with its reason and fix without grafting it back into
// MigrationSchema or offering closest-key guesses.
// PREVENTS: removed leaves silently falling back to unknown-field guesses or
// accepting migration parses when no replacement exists.
package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/config/redistribute/yang"
	_ "github.com/ze-software/ze/internal/component/hub/yang"
)

const (
	testDeletedLeaf   = "deleted-test-leaf"
	testDeletedReason = "Ze handles this itself."
	testDeletedFix    = "Delete the deleted-test-leaf line, then run ze config validate <file>."
)

func assertDeletedHint(t *testing.T, err error, wantPrefix string) {
	t.Helper()
	require.Error(t, err)
	msg := err.Error()
	assert.Contains(t, msg, wantPrefix+": "+testDeletedReason+"\n  fix: "+testDeletedFix)
	assert.NotContains(t, msg, "did you mean")
	assert.NotContains(t, msg, "ze config migrate")
}

func TestDeletedLeafRefusedWithReasonAndFix(t *testing.T) {
	t.Cleanup(RegisterDeletedLeafForTest([]string{"environment"}, testDeletedLeaf, testDeletedReason, testDeletedFix))
	t.Cleanup(RegisterDeletedLeafForTest([]string{"redistribute", "destination"}, testDeletedLeaf, testDeletedReason, testDeletedFix))

	schema, err := YANGSchema()
	require.NoError(t, err)

	const inContainer = "environment {\n\t" + testDeletedLeaf + " true\n}\n"
	containerWant := testDeletedLeaf + " is no longer a leaf of environment"
	_, err = NewParser(schema).Parse(inContainer)
	assertDeletedHint(t, err, containerWant)
	_, err = NewSetParser(schema).Parse("set environment " + testDeletedLeaf + " true\n")
	assertDeletedHint(t, err, containerWant)

	const inList = "redistribute {\n\tdestination ospf {\n\t\t" + testDeletedLeaf + " true\n\t}\n}\n"
	listWant := testDeletedLeaf + " is no longer a leaf of redistribute destination"
	_, err = NewParser(schema).Parse(inList)
	assertDeletedHint(t, err, listWant)
	_, err = NewSetParser(schema).Parse("set redistribute destination ospf " + testDeletedLeaf + " true\n")
	assertDeletedHint(t, err, listWant)

	migrationSchema, err := MigrationSchema()
	require.NoError(t, err)
	_, err = NewParser(migrationSchema).Parse(inContainer)
	assertDeletedHint(t, err, containerWant)
}

func TestDeletedLeafForTestRestores(t *testing.T) {
	restore := RegisterDeletedLeafForTest([]string{"environment"}, testDeletedLeaf, testDeletedReason, testDeletedFix)
	restore()

	schema, err := YANGSchema()
	require.NoError(t, err)
	_, err = NewParser(schema).Parse("environment {\n\t" + testDeletedLeaf + " true\n}\n")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "is no longer a leaf of")
}

func TestDeletedLeafDuplicatePanics(t *testing.T) {
	t.Cleanup(RegisterDeletedLeafForTest([]string{"environment"}, testDeletedLeaf, testDeletedReason, testDeletedFix))
	assert.Panics(t, func() {
		MustRegisterDeletedLeaf([]string{"environment"}, testDeletedLeaf, testDeletedReason, testDeletedFix)
	})
}
