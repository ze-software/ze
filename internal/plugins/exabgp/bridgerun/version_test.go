package bridgerun

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	// The config component registers exabgp.api.*, and the bridge reads
	// them through env.Get, which refuses an unregistered key.
	_ "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/exabgp/bridge"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestScriptHeldToDetectedVersion runs a helper whose first deciding line is
// v4, through a real Fleet, and reads back what it was answered and fed.
//
// VALIDATES: X-2 (the first deciding command holds the helper), X-3 (a v6
// command from it answers error and reaches no peer), X-5/X-6 (its JSON events
// carry the v4 envelope), X-7 (`api version` answers this helper's version).
// AC-5, AC-9.
// PREVENTS: a 5.x helper fed 6.0 JSON, or its v6 line dispatched.
func TestScriptHeldToDetectedVersion(t *testing.T) {
	dir := t.TempDir()
	answers := filepath.Join(dir, "answers")
	events := filepath.Join(dir, "events")
	script := writeScript(t, dir, "v4.sh", ""+
		"echo 'announce route 1.1.1.1/32 next-hop 11.11.11.11'; read a; echo \"$a\" >> "+answers+"\n"+
		"echo 'peer * announce route 2.2.2.2/32 next-hop 22.22.22.22'; read a; echo \"$a\" >> "+answers+"; read a; echo \"$a\" >> "+answers+"\n"+
		"echo 'api version'; read a; echo \"$a\" >> "+answers+"; read a; echo \"$a\" >> "+answers+"\n"+
		"cat > "+events+"\n")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	rec := &recorder{}
	fleet := New(slogutil.DiscardLogger(), testFamilies, []Script{
		{Name: "v4", Argv: []string{script}, Encoder: bridge.EncoderJSON},
	})
	if err := fleet.Start(ctx, rec); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitFor(t, "the five answers", func() bool { return lines(t, answers) >= 5 })
	got := strings.Split(strings.TrimSpace(readFile(t, answers)), "\n")
	if got[0] != "done" {
		t.Errorf("answer to the v4 announce = %q, want done", got[0])
	}
	// X-13, X-14: the reason in the API 4 form, then the marker.
	if !strings.HasPrefix(got[1], "error: ") || got[2] != "error" {
		t.Errorf("answer to the v6 announce from a v4 helper = %q, %q, want error: <why> then error", got[1], got[2])
	}
	if got[3] != "API version: auto (this helper: 4)" || got[4] != "done" {
		t.Errorf("answer to api version = %q, %q", got[3], got[4])
	}
	for _, command := range rec.seen() {
		if strings.Contains(command, "2.2.2.2/32") {
			t.Errorf("the refused v6 line reached the engine: %q", command)
		}
	}

	fleet.Broadcast(`{"type":"state","peer":{"address":"127.0.0.1"},"state":"up"}`)
	waitFor(t, "the event", func() bool { return strings.Contains(readFile(t, events), "exabgp") })
	if line := readFile(t, events); !strings.Contains(line, `"exabgp": "4.0.1"`) {
		t.Errorf("event to a v4 JSON helper = %q, want the 4.0.1 envelope", line)
	}

	cancel()
	fleet.Stop()
}

// TestFleetRefusesAnInvalidAPIVersionSetting: a setting ExaBGP refuses stops
// the fleet at Start, with the reason and the fix.
func TestFleetRefusesAnInvalidAPIVersionSetting(t *testing.T) {
	t.Setenv("exabgp.api.version", "5")
	env.ResetCache()
	t.Cleanup(env.ResetCache)
	fleet := New(slogutil.DiscardLogger(), testFamilies, nil)
	err := fleet.Start(context.Background(), &recorder{})
	if err == nil {
		t.Fatalf("Start accepted exabgp.api.version 5")
	}
	if !strings.Contains(err.Error(), "got 5") || !strings.Contains(err.Error(), "version auto|4|6") {
		t.Errorf("error = %v", err)
	}
	fleet.Stop()
}

// TestAPIVersionLineMovesOnlyItsScript verifies E-5: each wrapper owns its own
// Fleet and its own apiSetting, so an `api version <v>` line from script A
// moves script A's Fleet alone and leaves script B's Fleet unaffected.
//
// VALIDATES: E-5 per-wrapper API version isolation across two independent Fleets.
// PREVENTS: a global or shared API version setting letting one script move another.
func TestAPIVersionLineMovesOnlyItsScript(t *testing.T) {
	dir := t.TempDir()
	answersA := filepath.Join(dir, "a.answers")
	answersB := filepath.Join(dir, "b.answers")

	scriptA := writeScript(t, dir, "a.sh", ""+
		"echo 'api version 4'; read a; echo \"$a\" >> "+answersA+"; read a; echo \"$a\" >> "+answersA+"\n"+
		"echo 'api version'; read a; echo \"$a\" >> "+answersA+"; read a; echo \"$a\" >> "+answersA+"\n"+
		"read never\n")
	scriptB := writeScript(t, dir, "b.sh", ""+
		"echo 'system api version'; read a; echo \"$a\" >> "+answersB+"; read a; echo \"$a\" >> "+answersB+"\n"+
		"read never\n")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	fleetA := New(slogutil.DiscardLogger(), testFamilies, []Script{
		{Name: "script-a", Argv: []string{scriptA}, Encoder: bridge.EncoderJSON},
	})
	if err := fleetA.Start(ctx, &recorder{}); err != nil {
		t.Fatalf("fleetA Start: %v", err)
	}
	waitFor(t, "script A to change its API version", func() bool {
		return lines(t, answersA) >= 4
	})

	fleetB := New(slogutil.DiscardLogger(), testFamilies, []Script{
		{Name: "script-b", Argv: []string{scriptB}, Encoder: bridge.EncoderJSON},
	})
	if err := fleetB.Start(ctx, &recorder{}); err != nil {
		t.Fatalf("fleetB Start: %v", err)
	}
	waitFor(t, "script B to answer its API version", func() bool {
		return lines(t, answersB) >= 2
	})

	cancel()
	fleetA.Stop()
	fleetB.Stop()

	gotA := strings.Split(strings.TrimSpace(readFile(t, answersA)), "\n")
	if len(gotA) < 4 || gotA[2] != "API version: 4 (this helper: 4)" {
		t.Errorf("script A api version answer = %q, want API version: 4 (this helper: 4)", gotA)
	}
	gotB := strings.Split(strings.TrimSpace(readFile(t, answersB)), "\n")
	wantB := `{"api_version": "auto", "helper_api_version": "6"}`
	if len(gotB) < 2 || gotB[0] != wantB {
		t.Errorf("script B api version answer = %q, want %s", gotB, wantB)
	}
}

// dispositionRecorder implements both Dispatcher and ExitDispositionSetter,
// recording every exit-disposition call and command dispatch in exact arrival
// order so tests can prove SetExitDisposition settles before the first route.
type dispositionRecorder struct {
	mu           sync.Mutex
	dispositions []string
	events       []string
}

func (r *dispositionRecorder) DispatchCommand(_ context.Context, command string) (string, json.RawMessage, error) {
	r.mu.Lock()
	r.events = append(r.events, "dispatch:"+command)
	r.mu.Unlock()
	return "", nil, nil
}

func (r *dispositionRecorder) SetExitDisposition(_ context.Context, disposition string) error {
	r.mu.Lock()
	r.dispositions = append(r.dispositions, disposition)
	r.events = append(r.events, "disposition:"+disposition)
	r.mu.Unlock()
	return nil
}

func (r *dispositionRecorder) snapshot() (dispositions, events []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.dispositions), slices.Clone(r.events)
}

// TestWrapperStatesExitDispositionOnVersionAdopt verifies AC-3 and AC-10:
// pinned API 4 states "keep" at Start before any route arrives, auto-detected
// API 4 states "keep" before the first route is dispatched, API 6 states
// "withdraw", and a switch from API 4 to API 6 states "withdraw".
//
// VALIDATES: AC-3, AC-10 -- runtime exit disposition wired through ScriptVersion.SetOnAdopt.
// PREVENTS: an immediate exit after an API 4 script's first announce withdrawing
// its routes because SetExitDisposition ran late or never ran.
func TestWrapperStatesExitDispositionOnVersionAdopt(t *testing.T) {
	t.Run("pinned_api_4_calls_keep_at_start", func(t *testing.T) {
		t.Setenv("exabgp.api.version", "4")
		env.ResetCache()
		t.Cleanup(env.ResetCache)

		dir := t.TempDir()
		script := writeScript(t, dir, "pinned4.sh", "read never\n")

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		rec := &dispositionRecorder{}
		fleet := New(slogutil.DiscardLogger(), testFamilies, []Script{
			{Name: "pinned4", Argv: []string{script}, Encoder: bridge.EncoderText},
		})
		if err := fleet.Start(ctx, rec); err != nil {
			t.Fatalf("Start: %v", err)
		}
		dispositions, _ := rec.snapshot()
		if !slices.Equal(dispositions, []string{rpc.ExitDispositionKeep}) {
			t.Errorf("dispositions = %v, want [%s]", dispositions, rpc.ExitDispositionKeep)
		}
		cancel()
		fleet.Stop()
	})

	t.Run("auto_detected_api_4_calls_keep_before_first_route", func(t *testing.T) {
		dir := t.TempDir()
		answers := filepath.Join(dir, "answers")
		script := writeScript(t, dir, "auto4.sh",
			"echo 'announce route 1.1.1.1/32 next-hop 10.0.0.1'; read a; echo \"$a\" >> "+answers+"\nread never\n")

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		rec := &dispositionRecorder{}
		fleet := New(slogutil.DiscardLogger(), testFamilies, []Script{
			{Name: "auto4", Argv: []string{script}, Encoder: bridge.EncoderText},
		})
		if err := fleet.Start(ctx, rec); err != nil {
			t.Fatalf("Start: %v", err)
		}
		waitFor(t, "v4 announce answered", func() bool { return lines(t, answers) >= 1 })

		dispositions, events := rec.snapshot()
		if !slices.Equal(dispositions, []string{rpc.ExitDispositionKeep}) {
			t.Errorf("dispositions = %v, want [%s]", dispositions, rpc.ExitDispositionKeep)
		}
		if len(events) < 2 || events[0] != "disposition:"+rpc.ExitDispositionKeep || !strings.HasPrefix(events[1], "dispatch:send bgp") {
			t.Errorf("events = %v, want disposition:keep strictly before first route dispatch", events)
		}
		cancel()
		fleet.Stop()
	})

	t.Run("api_6_and_switch_from_4_to_6_call_withdraw", func(t *testing.T) {
		dir := t.TempDir()
		answers := filepath.Join(dir, "answers")
		script := writeScript(t, dir, "v6.sh",
			"echo 'peer * announce route 2.2.2.2/32 next-hop 10.0.0.1'; read a; echo \"$a\" >> "+answers+"\nread never\n")

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		rec := &dispositionRecorder{}
		fleet := New(slogutil.DiscardLogger(), testFamilies, []Script{
			{Name: "v6", Argv: []string{script}, Encoder: bridge.EncoderJSON},
		})
		if err := fleet.Start(ctx, rec); err != nil {
			t.Fatalf("Start: %v", err)
		}
		waitFor(t, "v6 announce answered", func() bool { return lines(t, answers) >= 1 })

		dispositions, _ := rec.snapshot()
		if !slices.Equal(dispositions, []string{rpc.ExitDispositionWithdraw}) {
			t.Errorf("v6 dispositions = %v, want [%s]", dispositions, rpc.ExitDispositionWithdraw)
		}

		// Simulate adopting API 4 then switching to API 6 via api version + Reset.
		recSwitch := &dispositionRecorder{}
		fleetSwitch := New(slogutil.DiscardLogger(), testFamilies, []Script{
			{Name: "switcher", Argv: []string{script}, Encoder: bridge.EncoderText},
		})
		s := fleetSwitch.scripts[0]
		s.bindExitDisposition(ctx, recSwitch)
		fleetSwitch.apiSetting.Store(uint32(bridge.APIV4))
		s.api.Reset()
		_, failed := s.api.Answer(bridge.APIVersionRequest{Words: []string{"6"}})
		if failed {
			t.Fatal("api version 6 should succeed")
		}
		s.api.Reset()

		switchDispositions, _ := recSwitch.snapshot()
		want := []string{rpc.ExitDispositionKeep, rpc.ExitDispositionWithdraw}
		if !slices.Equal(switchDispositions, want) {
			t.Errorf("switch dispositions = %v, want %v", switchDispositions, want)
		}

		cancel()
		fleet.Stop()
	})
}
