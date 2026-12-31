// Related: cycle.go -- the check these tests drive against a simulated lab
// Related: bngblaster.go -- the options and configuration

package bngblaster

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// fakeLab plays both containers. Its fields plant the one fault a test wants
// the check to catch.
type fakeLab struct {
	lines   int
	up      map[int]bool
	running bool
	files   int
	stops   int

	duplicateAddress bool
	leakFiles        bool
	keepInterfaces   bool
	stopTakesAll     bool
	neverNotices     bool
	stuckLine        bool

	ghosts int
}

func newFakeLab(lines int) *fakeLab {
	return &fakeLab{lines: lines, up: map[int]bool{}, files: 20}
}

func (f *fakeLab) startAll() {
	for id := 1; id <= f.lines; id++ {
		f.up[id] = !f.stuckLine || id != f.lines
	}
}

func (f *fakeLab) ExecDetached(_ context.Context, peer string, argv []string, _ []interoplab.EnvironmentVariable) error {
	if peer != PeerName || !strings.Contains(argv[2], "exec bngblaster") {
		return fmt.Errorf("unexpected detached command on %s: %v", peer, argv)
	}
	f.running = true
	f.startAll()
	return nil
}

func (f *fakeLab) Exec(_ context.Context, peer string, argv []string, _ []interoplab.EnvironmentVariable) (interoplab.CommandResult, error) {
	answer := func(text string) (interoplab.CommandResult, error) {
		return interoplab.CommandResult{Stdout: text}, nil
	}
	if peer == "ze" {
		if argv[0] == "ls" {
			names := []string{"lo", "eth0"}
			for index := range f.zeLines() {
				names = append(names, "ppp"+strconv.Itoa(index))
			}
			if f.keepInterfaces && f.stops > 0 {
				names = append(names, "ppp999")
			}
			return answer(strings.Join(names, "\n"))
		}
		return answer(fmt.Sprintf("%d 12 40960\n", f.files))
	}
	if argv[0] == "sh" {
		f.running = false
		if f.neverNotices {
			f.ghosts = len(f.established())
		}
		f.up = map[int]bool{}
		return answer("")
	}
	if !f.running {
		return interoplab.CommandResult{}, fmt.Errorf("bngblaster is not running")
	}
	switch argv[2] {
	case "session-counters":
		established := len(f.established())
		return answer(fmt.Sprintf(`{"status":"ok","session-counters":{"sessions":%d,"sessions-established":%d,"sessions-terminated":%d}}`,
			f.lines, established, f.lines-established))
	case "session-start":
		f.startAll()
	case "session-stop":
		f.stops++
		if len(argv) > 3 && !f.stopTakesAll {
			delete(f.up, 1)
			break
		}
		f.up = map[int]bool{}
		if f.leakFiles {
			f.files += f.lines
		}
	case "session-summary":
		first, _ := strconv.Atoi(argv[4])
		last, _ := strconv.Atoi(argv[6])
		var entries []line
		for id := first; id <= last; id++ {
			address := netip.AddrFrom4([4]byte{10, 64, byte(id >> 8), byte(id)})
			if f.duplicateAddress && id == f.lines {
				address = netip.AddrFrom4([4]byte{10, 64, 0, 1})
			}
			entries = append(entries, line{ID: id, State: stateEstablished, Address: address.String()})
		}
		body, err := json.Marshal(map[string]any{"status": "ok", "session-summary": entries})
		return interoplab.CommandResult{Stdout: string(body)}, err
	}
	return answer(`{"status":"ok","code":200}`)
}

func (f *fakeLab) established() []int {
	var ids []int
	for id, up := range f.up {
		if up {
			ids = append(ids, id)
		}
	}
	return ids
}

func (f *fakeLab) zeLines() int { return len(f.established()) + f.ghosts }

func checkFake(t *testing.T, lab *fakeLab) (string, error) {
	t.Helper()
	var out bytes.Buffer
	var err error
	synctest.Test(t, func(t *testing.T) {
		run := Run{Lab: lab, Access: AccessPPPoE, Options: Options{Lines: lab.lines, Cycles: 2, Rate: 100},
			ZePeer: "ze", ZeSessions: func(context.Context) (int, error) { return lab.zeLines(), nil }, Out: &out}
		err = run.Check(t.Context())
	})
	return out.String(), err
}

// VALIDATES: a healthy gateway passes every step, with more lines than one
// session-summary page holds.
// PREVENTS: a check that reports success before it ran every step.
func TestCheckPassesAHealthyGateway(t *testing.T) {
	out, err := checkFake(t, newFakeLab(summaryPage+1))
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{"cycle 1: up", "one line leaves", "cycle 1: down", "cycle 2: up", "cycle 2: down",
		"power cut", "after the power cut: up", "last: down"} {
		if !strings.Contains(out, step) {
			t.Errorf("the run never reported %q:\n%s", step, out)
		}
	}
}

// VALIDATES: each fault this check exists for makes it fail, by name.
// PREVENTS: a green run against a gateway that leaks, or that gives one
// address to two homes.
func TestCheckCatchesEachPlantedFault(t *testing.T) {
	for _, test := range []struct {
		name  string
		plant func(*fakeLab)
		want  string
	}{
		{"a line that never comes up", func(f *fakeLab) { f.stuckLine = true }, "not every line came up"},
		{"one address on two lines", func(f *fakeLab) { f.duplicateAddress = true }, "lines 1 and 40 both have the address 10.64.0.1"},
		{"a PPP interface left behind", func(f *fakeLab) { f.keepInterfaces = true }, "its kernel holds"},
		{"one line that takes the others down", func(f *fakeLab) { f.stopTakesAll = true }, "one line leaves"},
		{"files kept for each line", func(f *fakeLab) { f.leakFiles = true }, "ze keeps open files"},
		{"homes that vanish unnoticed", func(f *fakeLab) { f.neverNotices = true }, "power cut: ze reports 40 sessions"},
	} {
		t.Run(test.name, func(t *testing.T) {
			lab := newFakeLab(40)
			test.plant(lab)
			_, err := checkFake(t, lab)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Check error = %v, want one that says %q", err, test.want)
			}
		})
	}
}

// VALIDATES: the size of a run is read exactly, and a bad size is refused.
// PREVENTS: a typing error that runs 100 lines and is reported as 50000.
func TestReadOptions(t *testing.T) {
	lookup := func(values map[string]string) func(string) (string, bool) {
		return func(name string) (string, bool) { value, ok := values[name]; return value, ok }
	}
	got, err := ReadOptions(lookup(nil))
	if err != nil || got != (Options{Lines: defaultLines, Cycles: defaultCycles, Rate: defaultRate}) {
		t.Fatalf("defaults = %+v, %v", got, err)
	}
	got, err = ReadOptions(lookup(map[string]string{linesVariable: "65000", cyclesVariable: "1", rateVariable: "65535"}))
	if err != nil || got != (Options{Lines: 65000, Cycles: 1, Rate: 65535}) {
		t.Fatalf("limits = %+v, %v", got, err)
	}
	for name, values := range map[string][]string{
		linesVariable: {"0", "65001", "-1", "many"}, cyclesVariable: {"0", "1001"}, rateVariable: {"0", "65536"},
	} {
		for _, value := range values {
			if _, err := ReadOptions(lookup(map[string]string{name: value})); err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%s=%s: error = %v, want a refusal that names it", name, value, err)
			}
		}
	}
}

// VALIDATES: each access type renders the mode it needs, and an unset one is
// refused.
// PREVENTS: an L2TP run that silently dials PPPoE, or the reverse.
func TestConfigSelectsTheAccessType(t *testing.T) {
	options := Options{Lines: 10, Cycles: 1, Rate: 50}
	tunnel := Tunnel{Client: netip.MustParsePrefix("172.29.0.20/24"), Server: netip.MustParseAddr("172.29.0.2")}
	for _, test := range []struct {
		access Access
		want   []string
		absent string
	}{
		{AccessPPPoE, []string{`"type":"pppoe"`, `"vlan-mode":"N:1"`, `"count":10`}, `l2tp-client`},
		{AccessL2TP, []string{`"type":"pppol2tp"`, `"server-address":"172.29.0.2"`, `"address":"172.29.0.20/24"`}, `vlan-mode`},
	} {
		body, err := Config(test.access, options, tunnel)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range test.want {
			if !strings.Contains(string(body), want) {
				t.Errorf("access %d: %s lacks %s", test.access, body, want)
			}
		}
		if strings.Contains(string(body), test.absent) {
			t.Errorf("access %d: %s carries %s", test.access, body, test.absent)
		}
	}
	if _, err := Config(AccessUnspecified, options, tunnel); err == nil {
		t.Error("an unset access type was accepted")
	}
	if _, err := Config(AccessL2TP, options, Tunnel{}); err == nil {
		t.Error("an L2TP run with no addresses was accepted")
	}
}
