// Design: docs/architecture/fleet-interface.md -- the task kinds the sample answers

package sample

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSampleTaskKindsHaveWords pins every task kind the sample answers, the
// tasks the script creates included, to words of its own returned in KindWords.
func TestSampleTaskKindsHaveWords(t *testing.T) {
	source := newTestEstate(t)
	ctx := t.Context()

	kinds := map[string]string{}
	collect := func() {
		tasks, err := source.Tasks(ctx)
		require.NoError(t, err)
		for index := range tasks.Tasks {
			kinds[tasks.Tasks[index].Kind] = tasks.Tasks[index].KindWords
		}
	}

	collect()
	var stepper Stepper = source
	for range scriptSteps {
		_, err := stepper.Step()
		require.NoError(t, err)
		collect()
	}

	require.NotEmpty(t, kinds)
	for kind, words := range kinds {
		assert.NotEmpty(t, words, "task kind %q has empty KindWords", kind)
		assert.NotEqual(t, kind, words, "task kind %q has no display words", kind)
	}
}
