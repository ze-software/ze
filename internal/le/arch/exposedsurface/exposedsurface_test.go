// Related: exposedsurface.go -- the scan these tests drive from its entry point
// Related: entries.go -- the declared entry points verified against the checkout

package archexposedsurface

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
	testfuzz "github.com/ze-software/ze/internal/le/test/fuzz"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("create %s: %v", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	return dir
}

const readerSource = `package sample

import "net"

type server struct{ conn *net.UDPConn }

func (s *server) readLoop() {
	buf := make([]byte, 1500)
	_, _, _ = s.conn.ReadFromUDP(buf)
}
`

// declared answers the entry that covers readerSource.
func declared(fuzz ...string) Entry {
	return Entry{
		Name:      "sample",
		Sites:     []Site{{File: "internal/sample/reader.go", Func: "server.readLoop"}},
		Transport: "UDP 4000",
		Default:   "only when configured",
		Trust:     "none",
		State:     "none",
		Work:      "its own goroutine",
		Limit:     "1500 octets",
		Fuzz:      fuzz,
		NoFuzz:    "",
	}
}

// problems answers the text of each finding.
func problems(findings Findings) []string {
	var out []string
	for _, finding := range findings {
		out = append(out, finding.File+"#"+finding.Func+": "+finding.Problem)
	}
	return out
}

// VALIDATES: AC-2 -- a reader of network input with no entry is refused, and
// the finding names its file and function.
// PREVENTS: a listener added after the attacks that nothing attacks.
func TestExposedSurfaceRefusesUndeclaredReader(t *testing.T) {
	tree := writeTree(t, map[string]string{"internal/sample/reader.go": readerSource})

	findings, err := Check(tree, 0, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"internal/sample/reader.go#server.readLoop: " + problemUndeclared}
	if got := problems(findings); !slices.Equal(got, want) {
		t.Fatalf("findings %q, want %q", got, want)
	}
	if text := findings.Text(); !strings.Contains(text, entriesFile) {
		t.Errorf("the answer does not say where an entry goes: %s", text)
	}
}

// VALIDATES: AC-3 -- an entry whose fuzz target does not exist is refused, and
// an entry that names one that exists is not.
// PREVENTS: a renamed target that leaves its entry point unattacked.
func TestExposedSurfaceRefusesMissingAttack(t *testing.T) {
	tree := writeTree(t, map[string]string{"internal/sample/reader.go": readerSource})
	targets := []testfuzz.Target{{Name: "FuzzSample", Package: "./internal/sample"}}

	findings, err := Check(tree, 0, []Entry{declared("./internal/sample.FuzzSample")}, nil, targets)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("a complete entry is refused: %q", problems(findings))
	}

	findings, err = Check(tree, 0, []Entry{declared("./internal/sample.FuzzRenamed")}, nil, targets)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 {
		t.Fatalf("findings %q, want the missing target alone", problems(findings))
	}
	if !strings.Contains(findings[0].Problem, "./internal/sample.FuzzRenamed") {
		t.Errorf("the finding does not name the missing target: %s", findings[0].Problem)
	}
}

// VALIDATES: AC-1 -- an entry or an exemption that no longer matches a reader,
// a field left empty, and an entry with neither a target nor a reason are each
// refused.
// PREVENTS: a list that describes code that is gone, or that says nothing.
func TestExposedSurfaceRefusesAnIncompleteList(t *testing.T) {
	tree := writeTree(t, map[string]string{"internal/sample/reader.go": readerSource})
	targets := []testfuzz.Target{{Name: "FuzzSample", Package: "./internal/sample"}}
	complete := declared("./internal/sample.FuzzSample")

	stale := complete
	stale.Sites = append(slices.Clone(complete.Sites), Site{File: "internal/sample/reader.go", Func: "gone"})
	empty := complete
	empty.State = ""
	unattacked := complete
	unattacked.Fuzz = nil
	twice := complete
	twice.Name = "sample again"

	cases := map[string]struct {
		entries    []Entry
		exemptions []Exemption
		want       string
	}{
		"stale entry":     {[]Entry{stale}, nil, problemStale},
		"empty field":     {[]Entry{empty}, nil, "state"},
		"no attack":       {[]Entry{unattacked}, nil, problemNoAttack},
		"declared twice":  {[]Entry{complete, twice}, nil, problemTwice},
		"stale exemption": {[]Entry{complete}, []Exemption{{Site: Site{File: "internal/sample/reader.go", Func: "gone"}, Reason: "r"}}, problemStale},
		"no reason":       {nil, []Exemption{{Site: complete.Sites[0]}}, problemNoReason},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			findings, err := Check(tree, 0, tc.entries, tc.exemptions, targets)
			if err != nil {
				t.Fatal(err)
			}
			if len(findings) != 1 {
				t.Fatalf("findings %q, want one", problems(findings))
			}
			if !strings.Contains(findings[0].Problem, tc.want) {
				t.Errorf("finding %q does not say %q", findings[0].Problem, tc.want)
			}
		})
	}
}

// VALIDATES: the scan sees each way Ze opens a socket or reads a datagram, and
// nothing in tests, in tools that do not ship, or in a call that only looks
// alike.
// PREVENTS: a reader that escapes the list because of how it is spelled.
func TestExposedSurfaceFindsEachWayToReadTheNetwork(t *testing.T) {
	tree := writeTree(t, map[string]string{
		"internal/sample/forms.go": `package sample

import (
	"context"
	"net"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/vrffollow"
)

type group struct{}

func (group) Listen(name string) {}

func tcp()       { _, _ = network.Listen(context.Background(), "tcp", ":1") }
func helper()    { _, _ = vrffollow.Listen(context.Background(), vrffollow.ListenerInputs{}) }
func refusal()   { _ = network.ListenError(network.ListenSite{}, nil) }
func config()    { _, _ = (&net.ListenConfig{}).ListenPacket(context.Background(), "udp", ":1") }
func multicast() { _, _ = net.ListenMulticastUDP("udp4", nil, nil) }
func raw()       { _, _ = unix.Socket(unix.AF_PACKET, unix.SOCK_RAW, 0) }
func netlink()   { _, _ = unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW, 0) }
func recv(fd int, b []byte) { _, _, _ = unix.Recvfrom(fd, b, 0) }
func message(c *net.UDPConn, b []byte) { _, _, _, _, _ = c.ReadMsgUDPAddrPort(b, nil) }
func inner() func(c net.PacketConn) {
	return func(c net.PacketConn) { _, _, _ = c.ReadFrom(make([]byte, 1)) }
}
func decode(h interface{ ReadFrom(b []byte) error }) { err := h.ReadFrom(nil); _ = err }
func unrelated() { group{}.Listen("name") }
`,
		"internal/sample/forms_test.go": "package sample\n\nimport \"net\"\n\nfunc inTest() { _, _ = net.ListenPacket(\"udp\", \":1\") }\n",
		"internal/le/tool/tool.go":      "package tool\n\nimport \"net\"\n\nfunc tool() { _, _ = net.ListenPacket(\"udp\", \":1\") }\n",
	})

	findings, err := Check(tree, 0, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, finding := range findings {
		got = append(got, finding.Func)
	}
	slices.Sort(got)
	want := []string{"config", "helper", "inner", "message", "multicast", "raw", "recv", "tcp"}
	if !slices.Equal(got, want) {
		t.Fatalf("readers %q, want %q", got, want)
	}
}

// VALIDATES: a tree with too few files is refused, not passed.
func TestExposedSurfaceRefusesATreeItDidNotRead(t *testing.T) {
	tree := writeTree(t, map[string]string{"internal/sample/reader.go": readerSource})
	if _, err := Check(tree, 2, nil, nil, nil); err == nil {
		t.Fatal("a scan of one file satisfied a floor of two")
	}
}

// VALIDATES: AC-1 -- each place where this checkout reads the network has an
// entry with every field filled, or an exemption with its reason.
func TestExposedSurfacePassesTheTree(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	findings, err := CheckCheckout(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("%s", findings.Text())
	}
}

// VALIDATES: the scan catches net/http servers, return c.ReadFrom wrappers,
// syscall.Socket raw sockets, cooked AF_PACKET sockets, and net.FileListener /
// net.FilePacketConn, without matching 1-arg ListenAndServe wrappers, 1-return
// ReadFrom decoders, or DGRAM ioctl sockets.
func TestExposedSurfaceFindsHTTPAndReturnAndSocketForms(t *testing.T) {
	tree := writeTree(t, map[string]string{
		"internal/sample/more.go": `package sample

import (
	"context"
	"net"
	"net/http"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

type wrapper struct{}

func (wrapper) ListenAndServe(context.Context) error { return nil }

type multi[A, B any] struct{ conn *net.UDPConn }

func (m *multi[A, B]) readDirect() (int, net.Addr, error) {
	return m.conn.ReadFrom(nil)
}

func httpTop() error             { return http.ListenAndServe(":8080", nil) }
func httpTLSTop() error          { return http.ListenAndServeTLS(":8443", "c", "k", nil) }
func httpServer(s *http.Server)  { _ = s.ListenAndServe() }
func httpServerT(s *http.Server) { _ = s.ListenAndServeTLS("c", "k") }
func retRead(c net.PacketConn) (int, net.Addr, error) {
	return c.ReadFrom(nil)
}
func syscallRaw()           { _, _ = syscall.Socket(syscall.AF_INET, syscall.SOCK_RAW, 0) }
func packetDgram()          { _, _ = unix.Socket(unix.AF_PACKET, unix.SOCK_DGRAM, 0) }
func wrapFileL(f *os.File)  { _, _ = net.FileListener(f) }
func wrapFileP(f *os.File)  { _, _ = net.FilePacketConn(f) }
func safeWrapper(w wrapper) { _ = w.ListenAndServe(context.Background()) }
func safeDecode(h interface{ ReadFrom([]byte) error }) error {
	return h.ReadFrom(nil)
}
func safeIoctl()   { _, _ = unix.Socket(unix.AF_INET, unix.SOCK_DGRAM, 0) }
func safeNetlink() { _, _ = syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW, 0) }
`,
	})

	findings, err := Check(tree, 0, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, finding := range findings {
		got = append(got, finding.Func)
	}
	slices.Sort(got)
	want := []string{
		"httpServer",
		"httpServerT",
		"httpTLSTop",
		"httpTop",
		"multi.readDirect",
		"packetDgram",
		"retRead",
		"syscallRaw",
		"wrapFileL",
		"wrapFileP",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("readers %q, want %q", got, want)
	}
}
