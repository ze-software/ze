// VALIDATES: the decode suite reads the Ze event of the one message a
//            `ze show bgp decode ... | json` answer carries, and refuses an
//            answer it could not have read: not that envelope, other than one
//            message, a message that did not decode.
// PREVENTS: a decode test compared against an answer the suite misread, such
//           as the human drawing of a line that forgot `| json`, or the first
//           of two messages.

package runner

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodedEventReadsTheOneMessage(t *testing.T) {
	event, err := decodedEvent([]byte(`{"bgp-decode":{"input":"stdin","messages":[{"hex":"FF","decoded":{"type":"bgp"}}]}}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"type":"bgp"}`, string(event))
}

func TestDecodedEventRefusesWhatItCannotRead(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer string
		wantIn string
	}{
		{"human drawing", "UPDATE message\n", "must end in | json"},
		{"other envelope", `{"bgp-encode":{}}`, "no bgp-decode envelope"},
		{"no message", `{"bgp-decode":{"messages":[]}}`, "holds 0 messages"},
		{"two messages", `{"bgp-decode":{"messages":[{"decoded":{}},{"decoded":{}}]}}`, "holds 2 messages"},
		{"undecoded", `{"bgp-decode":{"messages":[{"hex":"ZZ","error":"invalid hex"}]}}`, "did not decode: invalid hex"},
		{"no event", `{"bgp-decode":{"messages":[{"hex":"FF"}]}}`, "carries no decoded event"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodedEvent([]byte(tc.answer))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantIn)
		})
	}
}
