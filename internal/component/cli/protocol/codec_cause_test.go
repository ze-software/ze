// Related: codec.go -- OperErrToPayload, PayloadToOperErr.

package protocol

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: the client renders a refusal of the daemon exactly as the daemon
// would, the error it wraps included, over one line or several.
// PREVENTS: a refused load that says the input did not parse, with no line and
// no key.
func TestOperErrCauseCrossesTheWire(t *testing.T) {
	for name, cause := range map[string]error{
		"none":     nil,
		"one line": errors.New("line 4: unknown key timerx: did you mean timer?"),
		"lines":    errors.New("line 4: unknown key timerx\nfix: timer"),
	} {
		t.Run(name, func(t *testing.T) {
			want := opererr.Wrap(cause, "the input could not be parsed", "nothing was applied", "load terminal absolute replace")
			if cause == nil {
				want = opererr.New("the input could not be parsed", "nothing was applied", "load terminal absolute replace")
			}
			raw, err := json.Marshal(OperErrToPayload(want, "", ""))
			if err != nil {
				t.Fatal(err)
			}
			var payload OperErrPayload
			if err := json.Unmarshal(raw, &payload); err != nil {
				t.Fatal(err)
			}
			if got := PayloadToOperErr(&payload).Error(); got != want.Error() {
				t.Fatalf("client reads:\n%s\nwant:\n%s", got, want.Error())
			}
		})
	}
}
