// Design: docs/contributing/documentation-testing.md -- the emit-without-subscribe check
// Related: wiring_emit.go -- the check these tests drive

package docwiring

import (
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// emitDeclPath is the fixture file that declares every typed topic.
const emitDeclPath = "internal/alpha/events/events.go"

// emitDeclBody declares four topics: Heard and Lost are emitted, Quiet is
// never emitted, and External is emitted for receivers outside the tree.
const emitDeclBody = `package alphaevents

import "github.com/ze-software/ze/internal/core/events"

const Namespace = "alpha"

const (
	EventHeard    = "heard"
	EventLost     = "lost"
	EventQuiet    = "quiet"
	EventExternal = "external"
)

type Payload struct{}

var Heard = events.Register[*Payload](Namespace, EventHeard)

var Lost = events.Register[*Payload](Namespace, EventLost)

var Quiet = events.RegisterSignal(Namespace, EventQuiet)

var External = events.Register[*Payload](Namespace, EventExternal)
`

// emitProducerBody emits Heard, Lost and External.
const emitProducerBody = `package producer

import alphaevents "github.com/ze-software/ze/internal/alpha/events"

func publish(bus any) {
	alphaevents.Heard.Emit(bus, &alphaevents.Payload{})
	alphaevents.Lost.Emit(bus, &alphaevents.Payload{})
	alphaevents.External.Emit(bus, &alphaevents.Payload{})
}
`

// emitHeardConsumerBody subscribes Heard through its handle.
const emitHeardConsumerBody = `package consumer

import alphaevents "github.com/ze-software/ze/internal/alpha/events"

func listen(bus any) {
	alphaevents.Heard.Subscribe(bus, func(*alphaevents.Payload) {})
}
`

// writeEmitTree writes the fixture files under a fresh root and answers it.
func writeEmitTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// emitBaseTree is the declaring file, the producer and the Heard consumer,
// plus any extra files a test adds.
func emitBaseTree(extra map[string]string) map[string]string {
	files := map[string]string{
		emitDeclPath:                       emitDeclBody,
		"internal/alpha/producer/emit.go":  emitProducerBody,
		"internal/beta/consumer/listen.go": emitHeardConsumerBody,
	}
	maps.Copy(files, extra)
	return files
}

// declLine answers the line of the fixture declaration that names a handle.
func declLine(t *testing.T, name string) int {
	t.Helper()
	for i, line := range strings.Split(emitDeclBody, "\n") {
		if strings.HasPrefix(line, "var "+name+" = ") {
			return i + 1
		}
	}
	t.Fatalf("fixture declares no handle %s", name)
	return 0
}

// emitIssues runs the check over a fixture tree with an allowlist.
func emitIssues(t *testing.T, files map[string]string, exempt map[allowKey]bool) []string {
	t.Helper()
	issues, err := checkEmitWiring(writeEmitTree(t, files), exempt)
	if err != nil {
		t.Fatalf("check failed to read the tree: %v", err)
	}
	return issues
}

// externalExempt exempts the External topic, so a test's only finding is Lost
// unless the test says otherwise.
var externalExempt = map[allowKey]bool{{Path: emitDeclPath, Name: "External"}: true}

// hasTopicFinding reports whether an issue names the handle at its
// declaration and says nothing subscribes it.
func hasTopicFinding(t *testing.T, issues []string, name string) bool {
	t.Helper()
	prefix := emitDeclPath + ":" + strconv.Itoa(declLine(t, name)) + ": "
	for _, issue := range issues {
		if !strings.HasPrefix(issue, prefix) {
			continue
		}
		if !strings.Contains(issue, "(var "+name+")") {
			continue
		}
		if strings.Contains(issue, "no production code subscribes it") {
			return true
		}
	}
	return false
}

// TestEmitWithoutSubscribeIsReported proves an emitted topic nothing subscribes
// is reported with its declaring file, line and symbol, and a subscribed one
// is not.
//
// VALIDATES: AC-12, the emit-without-subscribe predicate over typed handles.
// PREVENTS: a topic like subevents.SessionRateChange emitted for a consumer
// that never subscribed, passing every gate.
func TestEmitWithoutSubscribeIsReported(t *testing.T) {
	issues := emitIssues(t, emitBaseTree(nil), externalExempt)
	if !hasTopicFinding(t, issues, "Lost") {
		t.Fatalf("the unsubscribed topic was not reported at its declaration: %q", issues)
	}
	if hasTopicFinding(t, issues, "Heard") {
		t.Fatalf("a subscribed topic was reported: %q", issues)
	}
	if len(issues) != 1 {
		t.Fatalf("got %q, want only the Lost finding", issues)
	}
}

// TestEmitWithoutSubscribeRespectsAllowlist proves wiringAllowlist exempts a
// topic by its handle's file and name, and only that topic.
//
// VALIDATES: AC-12, the reviewed exemption for a topic only external plugin
// processes receive.
// PREVENTS: an exemption that is ignored, or one that silences other topics.
func TestEmitWithoutSubscribeRespectsAllowlist(t *testing.T) {
	without := emitIssues(t, emitBaseTree(nil), nil)
	if !hasTopicFinding(t, without, "External") {
		t.Fatalf("with no exemption the External topic was not reported: %q", without)
	}
	with := emitIssues(t, emitBaseTree(nil), externalExempt)
	if hasTopicFinding(t, with, "External") {
		t.Fatalf("the exempt topic was still reported: %q", with)
	}
	if !hasTopicFinding(t, with, "Lost") {
		t.Fatalf("exempting External silenced Lost: %q", with)
	}
}

// TestEmitWithoutSubscribeSkipsUnemittedTopic proves a topic declared and not
// yet emitted is no finding: the guard judges emits, not declarations.
//
// VALIDATES: a declared-but-unemitted topic (Quiet) passes.
// PREVENTS: refusing the wiring phase of a spec that declares a topic before
// its producer and consumer land.
func TestEmitWithoutSubscribeSkipsUnemittedTopic(t *testing.T) {
	issues := emitIssues(t, emitBaseTree(nil), externalExempt)
	if hasTopicFinding(t, issues, "Quiet") {
		t.Fatalf("a topic nothing emits was reported: %q", issues)
	}
}

// TestEmitWithoutSubscribeIgnoresTestSubscribers proves a subscription only a
// test makes leaves the topic unsubscribed.
//
// VALIDATES: the production-code scope of the subscriber side.
// PREVENTS: a unit test's subscription standing in for the missing consumer.
func TestEmitWithoutSubscribeIgnoresTestSubscribers(t *testing.T) {
	issues := emitIssues(t, emitBaseTree(map[string]string{
		"internal/beta/consumer/lost_test.go": `package consumer

import alphaevents "github.com/ze-software/ze/internal/alpha/events"

func listenLost(bus any) {
	alphaevents.Lost.Subscribe(bus, func(*alphaevents.Payload) {})
}
`,
	}), externalExempt)
	if !hasTopicFinding(t, issues, "Lost") {
		t.Fatalf("a test-only subscriber counted as the consumer: %q", issues)
	}
}

// TestEmitWithoutSubscribeCountsEverySubscriberForm proves each production
// subscription form receives the topic: a second handle of the same topic in
// another package, a raw bus subscription, a MessageReceiveDecl, and a local
// handle whose namespace is computed at run time. A MessageSendDecl declares
// an emit and receives nothing.
//
// VALIDATES: the subscriber census matches every form the tree uses.
// PREVENTS: false findings on topics bgp-redistribute, the SDK plugins or a
// raw bus reader consume.
func TestEmitWithoutSubscribeCountsEverySubscriberForm(t *testing.T) {
	forms := map[string]string{
		"second handle": `package gamma

import "github.com/ze-software/ze/internal/core/events"

type lostPayload struct{}

var lost = events.Register[*lostPayload]("alpha", "lost")

func listen(bus any) { lost.Subscribe(bus, func(*lostPayload) {}) }
`,
		"raw bus": `package gamma

import alphaevents "github.com/ze-software/ze/internal/alpha/events"

type bus interface{ Subscribe(string, string, func(any)) func() }

func listen(b bus) { b.Subscribe(alphaevents.Namespace, alphaevents.EventLost, func(any) {}) }
`,
		"receive decl": `package gamma

import (
	alphaevents "github.com/ze-software/ze/internal/alpha/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func receives() []rpc.MessageReceiveDecl {
	return []rpc.MessageReceiveDecl{{Message: alphaevents.Namespace + ":" + alphaevents.EventLost}}
}
`,
		"local handle": `package gamma

import (
	alphaevents "github.com/ze-software/ze/internal/alpha/events"
	"github.com/ze-software/ze/internal/core/events"
)

func listen(bus any, names []string) {
	for _, name := range names {
		handle := events.Register[*alphaevents.Payload](name, alphaevents.EventLost)
		handle.Subscribe(bus, func(*alphaevents.Payload) {})
	}
}
`,
	}
	for form, body := range forms {
		t.Run(form, func(t *testing.T) {
			issues := emitIssues(t, emitBaseTree(map[string]string{"internal/gamma/listen.go": body}), externalExempt)
			if len(issues) != 0 {
				t.Fatalf("the %s subscription was not counted: %q", form, issues)
			}
		})
	}
	t.Run("send decl", func(t *testing.T) {
		issues := emitIssues(t, emitBaseTree(map[string]string{"internal/gamma/sends.go": `package gamma

import (
	alphaevents "github.com/ze-software/ze/internal/alpha/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func sends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{{Message: alphaevents.Namespace + ":" + alphaevents.EventLost}}
}
`}), externalExempt)
		if !hasTopicFinding(t, issues, "Lost") {
			t.Fatalf("a send declaration counted as a subscriber: %q", issues)
		}
	})
}

// TestEmitWithoutSubscribeIgnoresForwarder proves a subscription whose
// namespace and event type both come from its caller receives no topic.
//
// VALIDATES: a forwarder such as Event.Subscribe's own bus.Subscribe call
// matches nothing.
// PREVENTS: one generic forwarder making every topic read as subscribed.
func TestEmitWithoutSubscribeIgnoresForwarder(t *testing.T) {
	issues := emitIssues(t, emitBaseTree(map[string]string{"internal/gamma/forward.go": `package gamma

type bus interface{ Subscribe(string, string, func(any)) func() }

func forward(b bus, namespace, eventType string, handler func(any)) func() {
	return b.Subscribe(namespace, eventType, handler)
}
`}), externalExempt)
	if !hasTopicFinding(t, issues, "Lost") {
		t.Fatalf("a forwarder counted as a subscriber of every topic: %q", issues)
	}
}

// TestEmitWithoutSubscribeRefusesUnresolvedTopic proves a package-level handle
// whose topic does not resolve from constants is a finding: the check cannot
// answer for it, so it says so.
//
// VALIDATES: the refusal for a topic built at run time on a declared handle.
// PREVENTS: a handle the census cannot read passing as wired.
func TestEmitWithoutSubscribeRefusesUnresolvedTopic(t *testing.T) {
	issues := emitIssues(t, emitBaseTree(map[string]string{"internal/delta/events.go": `package delta

import "github.com/ze-software/ze/internal/core/events"

func namespace() string { return "delta" }

var Moved = events.RegisterSignal(namespace(), "moved")
`}), externalExempt)
	want := "internal/delta/events.go:7: typed handle Moved names a topic this check cannot resolve"
	found := false
	for _, issue := range issues {
		if strings.HasPrefix(issue, want) {
			found = true
		}
	}
	if !found {
		t.Fatalf("got %q, want a finding starting %q", issues, want)
	}
}

// TestEmitWiringCheckDeclaresFailureGroup proves the gate's check fails with
// the fix in its message and charges the declaring file.
//
// VALIDATES: the `./le doc wiring` entry of the predicate (checker.checkEmitWiring).
// PREVENTS: a finding that no failure group attributes to its file.
func TestEmitWiringCheckDeclaresFailureGroup(t *testing.T) {
	g := &checker{root: writeEmitTree(t, emitBaseTree(nil))}
	result := g.checkEmitWiring()
	if !result.Failed {
		t.Fatalf("the check passed a tree with unsubscribed topics: %+v", result)
	}
	if !strings.Contains(result.Message, "wiringAllowlist") {
		t.Fatalf("the failure names no fix: %q", result.Message)
	}
	if len(g.report.Groups) == 0 {
		t.Fatal("the failure declared no group")
	}
	charged := false
	for _, group := range g.report.Groups {
		for _, path := range group.Related {
			if path == emitDeclPath {
				charged = true
			}
		}
	}
	if !charged {
		t.Fatalf("no group charges %s: %+v", emitDeclPath, g.report.Groups)
	}
}
