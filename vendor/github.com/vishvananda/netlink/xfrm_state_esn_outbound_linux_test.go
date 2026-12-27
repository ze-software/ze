// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at:
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package netlink

import (
	"bytes"
	"testing"

	"github.com/vishvananda/netlink/nl"
)

// TestXfrmStateESNOutboundZeroWindow checks that an outbound ESN state
// (XFRM_SA_DIR_OUT) with ReplayWindow == 0 is accepted, sets XFRM_STATE_ESN,
// zeroes the legacy replay window, and encodes a 24-byte zero
// XFRMA_REPLAY_ESN_VAL payload (bmp_len=0, replay_window=0) as Linux 6.10+
// verify_replay and xfrm_init_replay require, while undirected and inbound ESN
// states with ReplayWindow == 0 are still refused.
func TestXfrmStateESNOutboundZeroWindow(t *testing.T) {
	outbound := &XfrmState{
		Spi:          0x1001,
		ESN:          true,
		ReplayWindow: 0,
		SADir:        XFRM_SA_DIR_OUT,
	}
	msg := &nl.XfrmUsersaInfo{ReplayWindow: 32}
	useReplayESN, err := xfrmStateApplyESN(outbound, msg)
	if err != nil {
		t.Fatalf("outbound ESN with ReplayWindow 0 returned error: %v", err)
	}
	if !useReplayESN {
		t.Error("outbound ESN: useReplayESN = false, want true")
	}
	if msg.Flags&nl.XFRM_STATE_ESN == 0 {
		t.Errorf("outbound ESN: flags = %#x, want XFRM_STATE_ESN set", msg.Flags)
	}
	if msg.ReplayWindow != 0 {
		t.Errorf("outbound ESN: legacy ReplayWindow = %d, want 0", msg.ReplayWindow)
	}
	esnPayload := writeReplayEsn(0)
	if len(esnPayload) != nl.SizeofXfrmReplayStateEsn {
		t.Fatalf("writeReplayEsn(0) len = %d, want %d", len(esnPayload), nl.SizeofXfrmReplayStateEsn)
	}
	if !bytes.Equal(esnPayload, make([]byte, nl.SizeofXfrmReplayStateEsn)) {
		t.Errorf("writeReplayEsn(0) = %x, want 24 zero bytes (bmp_len=0, replay_window=0)", esnPayload)
	}

	inbound := &XfrmState{
		Spi:          0x1002,
		ESN:          true,
		ReplayWindow: 64,
		SADir:        XFRM_SA_DIR_IN,
	}
	inMsg := &nl.XfrmUsersaInfo{ReplayWindow: 64}
	useReplayESN, err = xfrmStateApplyESN(inbound, inMsg)
	if err != nil {
		t.Fatalf("inbound ESN with ReplayWindow 64 returned error: %v", err)
	}
	if !useReplayESN || inMsg.Flags&nl.XFRM_STATE_ESN == 0 || inMsg.ReplayWindow != 0 {
		t.Errorf("inbound ESN: useReplayESN=%v flags=%#x replay=%d", useReplayESN, inMsg.Flags, inMsg.ReplayWindow)
	}

	for _, tc := range []struct {
		name string
		dir  SADir
	}{
		{name: "undirected", dir: 0},
		{name: "inbound", dir: XFRM_SA_DIR_IN},
	} {
		state := &XfrmState{
			Spi:          0x1003,
			ESN:          true,
			ReplayWindow: 0,
			SADir:        tc.dir,
		}
		if _, err := xfrmStateApplyESN(state, &nl.XfrmUsersaInfo{}); err == nil {
			t.Errorf("%s ESN with ReplayWindow 0: xfrmStateApplyESN accepted, want error", tc.name)
		}
		if err := (&Handle{}).xfrmStateAddOrUpdate(state, nl.XFRM_MSG_NEWSA); err == nil {
			t.Errorf("%s ESN with ReplayWindow 0: xfrmStateAddOrUpdate accepted, want error", tc.name)
		}
	}

	nonESN := &XfrmState{
		Spi:          0x1004,
		ESN:          false,
		ReplayWindow: 0,
		SADir:        XFRM_SA_DIR_OUT,
	}
	nonESNMsg := &nl.XfrmUsersaInfo{}
	useReplayESN, err = xfrmStateApplyESN(nonESN, nonESNMsg)
	if err != nil {
		t.Fatalf("non-ESN outbound with ReplayWindow 0 returned error: %v", err)
	}
	if useReplayESN || nonESNMsg.Flags&nl.XFRM_STATE_ESN != 0 {
		t.Errorf("non-ESN outbound: useReplayESN=%v flags=%#x, want false and 0", useReplayESN, nonESNMsg.Flags)
	}
}
