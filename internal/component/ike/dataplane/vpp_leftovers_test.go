// VALIDATES: spec-ipsec-rules-outlive-ze-in-vpp AC-7: the doctor reports the rules in VPP that no
// IPsec of this ze uses, and Ze changes nothing in VPP.
// PREVENTS: a router that drops traffic by rules that nobody names, a fix that takes the rules
// of a wanted tunnel away without saying so, and a doctor that waits for a silent VPP.

//go:build ze_vpp

package dataplane

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ipsec"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

func askAbout(ch api.Channel) []diagnostic.Diagnostic {
	return checkOldVPPRules(func() (api.Channel, error) { return ch, nil })
}

// loadVPPBackend says that a backend for VPP runs, as newVPPBackend does, for one test.
func loadVPPBackend(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { vppBackendLoaded.Store(false) })
	vppBackendLoaded.Store(true)
}

// requireOldRulesFinding fails the test unless got is the one finding, with both ways out and
// the condition beside the command that takes the rules away.
func requireOldRulesFinding(t *testing.T, got []diagnostic.Diagnostic) {
	t.Helper()
	if len(got) != 1 || got[0].Code != codeDoctorIPsecOldRulesKept || got[0].Severity != diagnostic.SeverityWarning {
		t.Fatalf("the doctor reports %+v, want one warning with %s", got, codeDoctorIPsecOldRulesKept)
	}
	if !strings.Contains(got[0].Message, "do not restart Ze or VPP") {
		t.Errorf("the finding does not warn of the restart: %s", got[0].Message)
	}
	wanted, unwanted, both := strings.Cut(got[0].Fix, "\nor, only if you want no IPsec on VPP, restart VPP:\n")
	if !both || !strings.Contains(wanted, "correct `vpn ipsec`") || unwanted != vppcomp.RestartCommand() {
		t.Errorf("the fix does not give the two ways with the condition: %q", got[0].Fix)
	}
}

// METHOD: a ze leaves its rules in VPP, and the next one runs no IPsec there, in each way that
// this can come about. The stand-in records every change.
func TestDoctorReportsRulesThatNobodyUses(t *testing.T) {
	t.Run("vpn ipsec deleted while no ze ran", func(t *testing.T) {
		v := newStandInVPP(t)
		leaveBehind(t, v, SPActionDiscard, 2000)
		requireOldRulesFinding(t, askAbout(v))
		if len(v.changes) != 0 {
			t.Errorf("the doctor changed %d things in VPP", len(v.changes))
		}
		if got := v.judge(3, standInProtected[0]); got != "protect" {
			t.Errorf("a packet of the old tunnel meets %q, want its tunnel entry", got)
		}
	})
	t.Run("a switch to another backend that VPP did not follow", func(t *testing.T) {
		v := newStandInVPP(t)
		loadVPPBackend(t)
		b := standInBackend(v)
		if _, err := standInStart(t, b, "wan0", SPActionDiscard, nil); err != nil {
			t.Fatal(err)
		}
		if got := askAbout(v); len(got) != 0 {
			t.Errorf("the doctor reports %+v while the backend runs", got)
		}
		v.refuses = func(msg api.Message) int32 {
			if m, ok := msg.(*ipsec.IpsecSpdAddDel); ok && !m.IsAdd {
				return int32(api.SYSCALL_ERROR_1)
			}
			return 0
		}
		if err := b.Close(); err == nil {
			t.Fatal("the close answers no error, although VPP kept the SPD")
		}
		requireOldRulesFinding(t, askAbout(v))
	})
	t.Run("a VPP that came late", func(t *testing.T) {
		v := newStandInVPP(t)
		leaveBehind(t, v, SPActionDiscard, 2000)
		connected := false
		open := func() (api.Channel, error) {
			if !connected {
				return nil, errors.New("not connected")
			}
			return v, nil
		}
		if got := checkOldVPPRules(open); len(got) != 0 {
			t.Errorf("without a connection the doctor reports %+v", got)
		}
		connected = true
		requireOldRulesFinding(t, checkOldVPPRules(open))
	})
}

// METHOD: a VPP without an SPD, one with the SPD of somebody else, and a backend that is loaded
// while the doctor asks.
func TestDoctorReportsNoRulesInUse(t *testing.T) {
	t.Run("no SPD", func(t *testing.T) {
		if got := askAbout(newStandInVPP(t)); len(got) != 0 {
			t.Errorf("the doctor reports %+v", got)
		}
	})
	t.Run("the SPD of somebody else", func(t *testing.T) {
		v := newStandInVPP(t)
		v.spds = []uint32{7}
		if got := askAbout(v); len(got) != 0 {
			t.Errorf("the doctor reports %+v", got)
		}
	})
	t.Run("a backend that is loaded meanwhile", func(t *testing.T) {
		v := newStandInVPP(t)
		leaveBehind(t, v, SPActionDiscard, 2000)
		v.silent = func(api.Message) bool {
			loadVPPBackend(t)
			return false
		}
		if got := askAbout(v); len(got) != 0 {
			t.Errorf("the doctor reports %+v", got)
		}
	})
}

// silentChannel is a VPP that never answers. A wait ends only by the limit of the channel.
type silentChannel struct {
	*standInVPP
	limit time.Duration
}

func (c *silentChannel) SetReplyTimeout(limit time.Duration) { c.limit = limit }

func (c *silentChannel) SendMultiRequest(api.Message) api.MultiRequestCtx { return c }

func (c *silentChannel) ReceiveReply(api.Message) (bool, error) {
	if c.limit == 0 {
		select {} // As in GoVPP: no limit waits for ever.
	}
	// sleep(test-clock): the limit that the doctor set runs out, as in GoVPP.
	time.Sleep(c.limit)
	return false, errors.New("no answer in time")
}

func TestSilentVPPDoesNotHoldTheDoctorUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		begun := time.Now()
		if got := askAbout(&silentChannel{standInVPP: newStandInVPP(t)}); len(got) != 0 {
			t.Errorf("the doctor reports %+v about a silent VPP", got)
		}
		if took := time.Since(begun); took > oldRulesAnswerMax {
			t.Errorf("the doctor waited %s, want %s at most", took, oldRulesAnswerMax)
		}
	})
}
