// Design: docs/architecture/api/commands.md — Stage 3 display metadata and payload contract checks for show bgp decode/encode
// Related: register.go, decode_answer.go, encode.go

package cli

import (
	"encoding/json"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
)

// TestShowBGPCommandPayloadContracts verifies that `show bgp decode` and
// `show bgp encode` declare `command.ShapeDoc`, empty `AddressFields`, and pass
// `commandtest.CheckCommandPayloadContract`.
//
// VALIDATES: AC-10 for `show bgp decode` and `show bgp encode`.
// PREVENTS: missing display-metadata registrations breaking `./le cli grammar`
// or row operators running against single-document decode/encode answers.
func TestShowBGPCommandPayloadContracts(t *testing.T) {
	for _, path := range []string{pathDecode, pathEncode} {
		shape, declared := command.ShapeForCommand(path)
		if !declared {
			t.Fatalf("%s declares no AnswerShape", path)
		}
		if shape != command.ShapeDoc {
			t.Errorf("%s shape = %s, want %s", path, shape, command.ShapeDoc)
		}
		if fields := command.AddressFieldsForCommand(path); len(fields) != 0 {
			t.Errorf("%s address fields = %v, want empty", path, fields)
		}
	}

	decodePayload, err := json.Marshal(decodeAnswer{
		Decode: decodeResult{
			Input: inputFormMessage,
			Messages: []decodedMessage{{
				Hex:     "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF001304",
				Decoded: json.RawMessage(`{"type":"keepalive"}`),
			}},
		},
	})
	if err != nil {
		t.Fatalf("marshal decodeAnswer: %v", err)
	}
	commandtest.AssertCommandPayloadContract(t, pathDecode, decodePayload)

	encodePayload, err := json.Marshal(encodeAnswer{
		Encode: encodeResult{
			Family: "ipv4/unicast",
			Part:   encodePartMessage,
			Hex:    "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF001304",
		},
	})
	if err != nil {
		t.Fatalf("marshal encodeAnswer: %v", err)
	}
	commandtest.AssertCommandPayloadContract(t, pathEncode, encodePayload)
}
