package fixture

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDaemonSameAnswer proves the comparison a .ci makes between a command's
// shorthand and its pipe form: it passes only when the pipe form held still
// across the shorthand run, carried the needle, and the shorthand answered the
// same bytes with exit zero.
//
// VALIDATES: equal answers pass; a shorthand that answers other bytes, or a
// refusal, fails at once while the pipe form holds still; a pipe form that
// moves between its two runs is bracketed again rather than judged; a needle
// that never appears is an error, never success.
// PREVENTS: two identical refusals or two empty answers passing as "the same
// answer", and an uptime tick between two runs failing a correct shorthand.
// MUTATION: drop the `short.stdout != before.stdout` guard and "shorthand
// answers other bytes" passes; drop the strings.Contains and "needle never
// appears" passes.
func TestDaemonSameAnswer(t *testing.T) {
	t.Run("same bytes", func(t *testing.T) {
		argv := installAwaitAnswerZe(t, `echo '[{"name":"edge1"}]'`)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		require.NoError(t, daemonSameAnswer(ctx, []string{`"name":"edge1"`, "show bgp peer | limit peer edge1", "show bgp peer edge1"}))
		assert.Equal(t, []string{
			"cli -c show bgp peer | limit peer edge1",
			"cli -c show bgp peer edge1",
			"cli -c show bgp peer | limit peer edge1",
		}, awaitAnswerCalls(t, argv), "one bracket: pipe form, shorthand, pipe form")
	})
	t.Run("shorthand answers other bytes", func(t *testing.T) {
		installAwaitAnswerZe(t, `if [ "$3" = "show bgp peer edge1" ]; then echo '[]'; exit 0; fi
echo '[{"name":"edge1"}]'`)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		err := daemonSameAnswer(ctx, []string{`"name":"edge1"`, "show bgp peer | limit peer edge1", "show bgp peer edge1"})
		require.Error(t, err, "a shorthand that answered other bytes passed")
		assert.Contains(t, err.Error(), "answered other bytes")
	})
	t.Run("shorthand refused", func(t *testing.T) {
		installAwaitAnswerZe(t, `if [ "$3" = "show bgp peer edge1" ]; then echo "show bgp peer edge1 selects no visible peer" >&2; exit 1; fi
echo '[{"name":"edge1"}]'`)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		err := daemonSameAnswer(ctx, []string{`"name":"edge1"`, "show bgp peer | limit peer edge1", "show bgp peer edge1"})
		require.Error(t, err, "a refused shorthand passed")
		assert.Contains(t, err.Error(), "exited 1")
	})
	t.Run("pipe form moves then holds", func(t *testing.T) {
		argv := installAwaitAnswerZe(t, `echo "[{\"name\":\"edge1\",\"tick\":$(( count < 4 ? count : 4 ))}]"`)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		require.NoError(t, daemonSameAnswer(ctx, []string{`"name":"edge1"`, "show bgp peer | limit peer edge1", "show bgp peer edge1"}))
		assert.Len(t, awaitAnswerCalls(t, argv), 6, "the first bracket moved, the second held still")
	})
	t.Run("needle never appears", func(t *testing.T) {
		installAwaitAnswerZe(t, `echo '[]'`)
		ctx, cancel := context.WithTimeout(t.Context(), 1500*time.Millisecond)
		defer cancel()
		err := daemonSameAnswer(ctx, []string{`"name":"edge1"`, "show bgp peer | limit peer edge1", "show bgp peer edge1"})
		require.Error(t, err, "an answer without the needle passed")
		assert.Contains(t, err.Error(), "never held still")
	})
	t.Run("one line twice", func(t *testing.T) {
		err := daemonSameAnswer(t.Context(), []string{"x", "show bgp", "show bgp"})
		require.Error(t, err)
	})
}

// TestJudgeSameAnswer pins each verdict of one bracket.
//
// VALIDATES: each guard of judgeSameAnswer answers its own verdict.
// PREVENTS: a failed pipe-form run read as a mismatch of the shorthand.
func TestJudgeSameAnswer(t *testing.T) {
	stable := &awaitAnswerRun{stdout: "edge1"}
	tests := []struct {
		name   string
		before *awaitAnswerRun
		short  *awaitAnswerRun
		after  *awaitAnswerRun
		want   sameAnswerVerdict
	}{
		{"equal", stable, &awaitAnswerRun{stdout: "edge1"}, stable, sameAnswerEqual},
		{"pipe form failed", &awaitAnswerRun{code: 1, stdout: "edge1"}, stable, stable, sameAnswerNotYet},
		{"pipe form moved", stable, stable, &awaitAnswerRun{stdout: "edge1 "}, sameAnswerNotYet},
		{"needle absent", &awaitAnswerRun{stdout: "core2"}, stable, &awaitAnswerRun{stdout: "core2"}, sameAnswerNotYet},
		{"shorthand refused", stable, &awaitAnswerRun{code: 1, stdout: "edge1"}, stable, sameAnswerDiffers},
		{"shorthand other bytes", stable, &awaitAnswerRun{stdout: "edge1\n"}, stable, sameAnswerDiffers},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, judgeSameAnswer("edge1", tt.before, tt.short, tt.after))
		})
	}
}
