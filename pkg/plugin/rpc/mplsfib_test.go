// VALIDATES: MPLSFIBEntry, MPLSFIBApplyInput, and MPLSFIBApplyOutput JSON
// round-tripping and wire validation invariants (20-bit label bounds, nonzero
// source, op/action checks, and remove-label-source mixing refusals).
// PREVENTS: malformed MPLS FIB RPC requests crossing the plugin boundary or
// losing JSON fields across external process transport.

package rpc

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMPLSFIBApplyJSONRoundTripAndValidation(t *testing.T) {
	t.Parallel()

	input := MPLSFIBApplyInput{
		ReplayToken: 42,
		Entries: []MPLSFIBEntry{
			{
				Action:  MPLSFIBActionAdd,
				Op:      MPLSFIBOpPop,
				InLabel: 100000,
				FEC:     "0.0.0.0/0",
				TableID: 1001,
				Source:  6,
			},
			{
				Action:  MPLSFIBActionAdd,
				Op:      MPLSFIBOpPop,
				InLabel: MPLSFIBMaxLabel,
				FEC:     "::/0",
				TableID: 1001,
				Source:  6,
			},
		},
	}
	require.NoError(t, input.Validate())

	raw, err := json.Marshal(input)
	require.NoError(t, err)

	var decoded MPLSFIBApplyInput
	require.NoError(t, json.Unmarshal(raw, &decoded))
	assert.Equal(t, input, decoded)

	out := MPLSFIBApplyOutput{Applied: 2}
	outRaw, err := json.Marshal(out)
	require.NoError(t, err)
	var outDecoded MPLSFIBApplyOutput
	require.NoError(t, json.Unmarshal(outRaw, &outDecoded))
	assert.Equal(t, out, outDecoded)
}

func TestMPLSFIBValidationBoundariesAndRefusals(t *testing.T) {
	t.Parallel()

	validBase := func() MPLSFIBEntry {
		return MPLSFIBEntry{
			Action:  MPLSFIBActionAdd,
			Op:      MPLSFIBOpPop,
			InLabel: 100000,
			FEC:     "0.0.0.0/0",
			TableID: 1001,
			Source:  6,
		}
	}

	// Boundary label values accepted at wire type layer: 0, 15, 1048575.
	for _, lbl := range []uint32{0, 15, MPLSFIBMaxLabel} {
		e := validBase()
		e.InLabel = lbl
		require.NoError(t, e.Validate(), "in-label %d within 20-bit bound", lbl)
	}

	// Boundary violation: 1048576 (> 20 bits).
	over := validBase()
	over.InLabel = MPLSFIBMaxLabel + 1
	require.Error(t, over.Validate())

	// OutLabel > 20 bits.
	overOut := MPLSFIBEntry{
		Action:    MPLSFIBActionAdd,
		Op:        MPLSFIBOpSwap,
		InLabel:   100,
		OutLabels: []uint32{MPLSFIBMaxLabel + 1},
		NextHop:   "192.0.2.1",
		Source:    6,
	}
	require.Error(t, overOut.Validate())

	// Zero source refused.
	zeroSrc := validBase()
	zeroSrc.Source = 0
	require.Error(t, zeroSrc.Validate())

	// Empty entries refused.
	emptyIn := MPLSFIBApplyInput{}
	require.Error(t, emptyIn.Validate())

	// Bad action / op / FEC / NextHop refused.
	badAction := validBase()
	badAction.Action = "replace"
	require.Error(t, badAction.Validate())

	badOp := validBase()
	badOp.Op = "deag"
	require.Error(t, badOp.Validate())

	badFEC := validBase()
	badFEC.FEC = "not-a-prefix"
	require.Error(t, badFEC.Validate())

	badNH := validBase()
	badNH.TableID = 0
	badNH.NextHop = "not-an-ip"
	require.Error(t, badNH.Validate())

	// Pop with both TableID and NextHop refused.
	popTableAndNH := validBase()
	popTableAndNH.NextHop = "192.0.2.1"
	require.Error(t, popTableAndNH.Validate())

	// remove-label-source valid alone without replay-token or extra fields.
	rmSrc := MPLSFIBApplyInput{
		Entries: []MPLSFIBEntry{{
			Action: MPLSFIBActionRemoveLabelSource,
			Source: 6,
		}},
	}
	require.NoError(t, rmSrc.Validate())

	// remove-label-source rejects replay mixing.
	rmReplay := rmSrc
	rmReplay.ReplayToken = 99
	require.Error(t, rmReplay.Validate())

	// remove-label-source rejects batch mixing.
	rmMixed := MPLSFIBApplyInput{
		Entries: []MPLSFIBEntry{
			{Action: MPLSFIBActionRemoveLabelSource, Source: 6},
			validBase(),
		},
	}
	require.Error(t, rmMixed.Validate())

	// remove-label-source rejects extra fields.
	for _, mutate := range []func(*MPLSFIBEntry){
		func(e *MPLSFIBEntry) { e.Op = MPLSFIBOpPop },
		func(e *MPLSFIBEntry) { e.InLabel = 100000 },
		func(e *MPLSFIBEntry) { e.FEC = "0.0.0.0/0" },
		func(e *MPLSFIBEntry) { e.TableID = 1001 },
		func(e *MPLSFIBEntry) { e.OutLabels = []uint32{100} },
		func(e *MPLSFIBEntry) { e.NextHop = "192.0.2.1" },
		func(e *MPLSFIBEntry) { e.PathMTU = 1500 },
	} {
		e := MPLSFIBEntry{Action: MPLSFIBActionRemoveLabelSource, Source: 6}
		mutate(&e)
		require.Error(t, e.Validate())
	}
}
