package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/clock"
)

// manualClock is a clock whose time moves only when a test says so.
type manualClock struct {
	clock.RealClock
	mu  sync.Mutex
	now time.Time
}

func (c *manualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *manualClock) advance(passed time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(passed)
}

// The places of the states of featureDeclaration.
const (
	featurePresent State = iota
	featureMissing
	featureNotConfigured
	featureDisabled
	featureUnreadable
)

const (
	featureAbout = "feature"
	featureOwner = "interface"
)

// featureDeclaration is a subject with every state that this package sets
// itself, and a number of each kind.
func featureDeclaration() SubjectDeclaration {
	return SubjectDeclaration{
		Target: "interface",
		About:  featureAbout,
		Labels: []string{"interface", "unit"},
		States: []string{
			featurePresent:       "present",
			featureMissing:       "missing",
			featureNotConfigured: "not-configured",
			featureDisabled:      "disabled",
			featureUnreadable:    "unreadable",
		},
		Numbers: []NumberDeclaration{
			{Type: "bytes_total", Kind: NumberRawTotal, Details: []DetailDeclaration{{Label: "direction", Options: []string{"in", "out"}}}},
			{Type: "events_total", Kind: NumberCounter, Details: []DetailDeclaration{{Label: "result", Options: []string{"started", "refused"}}}},
			{Type: "members", Kind: NumberGauge},
		},
		Owner: featureOwner,
	}
}

// subjectFixture is a set of subjects of its own, shown by its own registry.
type subjectFixture struct {
	set   *subjectSet
	reg   *PrometheusRegistry
	clock *manualClock
}

func newSubjectFixture(t *testing.T) *subjectFixture {
	t.Helper()
	source := &manualClock{now: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	f := &subjectFixture{set: newSubjectSet(source), reg: NewPrometheusRegistry(), clock: source}
	f.reg.registerSubjects(f.set)
	return f
}

func (f *subjectFixture) declare(t *testing.T, declaration SubjectDeclaration) *Subject {
	t.Helper()
	subject, err := f.set.declare(&declaration)
	require.NoError(t, err)
	return subject
}

// scrape returns the value of each line of a scrape, by its name and labels. It
// fails the test when the client refused the scrape.
func (f *subjectFixture) scrape(t *testing.T) map[string]string {
	t.Helper()
	recorder := httptest.NewRecorder()
	f.reg.Handler().ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	lines := make(map[string]string)
	for line := range strings.Lines(recorder.Body.String()) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		at := strings.LastIndexByte(line, ' ')
		require.Positive(t, at, line)
		lines[line[:at]] = strings.TrimSpace(line[at:])
	}
	return lines
}

// stateOf returns the state at 1 of an interface without a unit, or "" when the
// interface has no line. It fails when not exactly one state of a set is at 1.
func stateOf(t *testing.T, lines map[string]string, about, name string) string {
	t.Helper()
	prefix := `ze_interface_state{about="` + about + `",interface="` + name + `",state="`
	holds := ""
	found := 0
	for line, value := range lines {
		state, ok := strings.CutPrefix(line, prefix)
		if !ok {
			continue
		}
		state, ok = strings.CutSuffix(state, `"}`)
		if !ok {
			continue
		}
		found++
		if value == "0" {
			continue
		}
		require.Equal(t, "1", value, line)
		require.Empty(t, holds, "two states of %s are at 1: %s and %s", name, holds, state)
		holds = state
	}
	if found > 0 {
		require.NotEmpty(t, holds, "no state of %s is at 1", name)
	}
	return holds
}

// The lines of the numbers of an interface without a unit.
func bytesIn(name string) string {
	return `ze_interface_bytes_total{about="feature",direction="in",interface="` + name + `"}`
}

func eventsStarted(name string) string {
	return `ze_interface_events_total{about="feature",interface="` + name + `",result="started"}`
}

func members(name string) string {
	return `ze_interface_members{about="feature",interface="` + name + `"}`
}

// numberLines counts the lines of an interface that are no state.
func numberLines(lines map[string]string, name string) int {
	count := 0
	for line := range lines {
		if strings.HasPrefix(line, "ze_interface_state{") {
			continue
		}
		if strings.Contains(line, `interface="`+name+`"`) {
			count++
		}
	}
	return count
}

// used lists interfaces that all have one use.
func used(use Use, names ...string) []ObjectUse {
	objects := make([]ObjectUse, 0, len(names))
	for _, name := range names {
		objects = append(objects, ObjectUse{Name: ObjectName{name}, Use: use})
	}
	return objects
}

// startEvents counts started events of an interface through a new handle.
func startEvents(t *testing.T, subject *Subject, name string, count float64) {
	t.Helper()
	events, ok := subject.CounterOf(ObjectName{name}, "events_total", "started")
	require.True(t, ok)
	events.Add(count)
}

// panicText runs f, which must panic with a text, and returns it.
func panicText(t *testing.T, f func()) (text string) {
	t.Helper()
	defer func() {
		t.Helper()
		said, ok := recover().(string)
		require.True(t, ok, "it did not panic with a text")
		text = said
	}()
	f()
	return ""
}
