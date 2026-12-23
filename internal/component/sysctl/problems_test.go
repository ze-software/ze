// Design: docs/architecture/doctor-and-health-checks.md -- tests of the problems the sysctl plugin reports
// Related: problems.go -- the reports under test
// Related: config_apply_test.go -- applyBackend, the kernel that refuses a write

package sysctl

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	problemKeyAll    = "net.ipv4.conf.all.arp_ignore"
	problemKeyDevice = "net.ipv4.conf.eth0.arp_ignore"
)

// issueRecorder is a daemon that keeps each issue raised to it.
type issueRecorder struct {
	mu     sync.Mutex
	raised []sdk.Issue
}

func (r *issueRecorder) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.raised = append(r.raised, issue)
	return nil
}

func (r *issueRecorder) ClearIssue(context.Context, string, string) error { return nil }

// issues returns what q raised until now.
func (r *issueRecorder) issues(q *issuequeue.Queue) []sdk.Issue {
	q.Flush()
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]sdk.Issue(nil), r.raised...)
}

// newReportingStore returns a store on kernel that raises to the returned recorder and logs to
// the returned buffer.
func newReportingStore(t *testing.T, kernel backend) (*store, *issueRecorder, *syncBuffer) {
	t.Helper()
	logs := &syncBuffer{}
	s := newStore(kernel, slogutil.LoggerWithOutput("sysctl", "debug", logs))
	recorder := &issueRecorder{}
	s.issues = issuequeue.Start(recorder)
	t.Cleanup(s.issues.Stop)
	return s, recorder, logs
}

// VALIDATES: `ze show diagnostic` describes each code, and the daemon accepts a raise under it.
// PREVENTS: a raise that the daemon refuses because nothing declares its code.
// MUTATION: remove one RegisterEventCode call of register_doctor_codes.go.
func TestSysctlProblemCodesAreDeclared(t *testing.T) {
	for _, code := range []string{codeDoctorSysctlWriteFailed, codeDoctorSysctlDefaultConflict} {
		require.NotNil(t, diagnostic.Lookup(code), code)
		require.Contains(t, diagnostic.EventCodes(), code)
	}
}

// VALIDATES: a value that the kernel refuses to take back is logged and raised, with the key.
// PREVENTS: a stop, or a source that goes, leaving a kernel value behind with no doctor finding.
// MUTATION: make warnWriteFailed return before RaiseError, or drop its call in one of the paths.
func TestRefusedPutBackIsReported(t *testing.T) {
	for name, putBack := range map[string]func(*store){
		"stop":           func(s *store) { s.restoreAll() },
		"source leaves":  func(s *store) { s.clearSourceDefaults("profile:edge") },
		"profile leaves": func(s *store) { s.clearProfileDefaults("eth0") },
	} {
		t.Run(name, func(t *testing.T) {
			kernel := newApplyBackend()
			kernel.values[problemKeyDevice] = "0"
			s, recorder, logs := newReportingStore(t, kernel)
			_, err := s.setDefault(problemKeyDevice, "1", "profile:edge")
			require.NoError(t, err)
			require.Empty(t, recorder.issues(s.issues))

			kernel.refused[problemKeyDevice+"=0"] = true
			putBack(s)

			raised := recorder.issues(s.issues)
			require.Len(t, raised, 1)
			require.Equal(t, codeDoctorSysctlWriteFailed, raised[0].Code)
			require.Equal(t, problemKeyDevice, raised[0].Subject)
			require.Contains(t, raised[0].Message, errTestSysctlWrite.Error())
			require.Equal(t, "ze show sysctl", raised[0].Fix)
			require.Contains(t, logs.String(), "level=WARN")
			require.Contains(t, logs.String(), "code="+codeDoctorSysctlWriteFailed)
		})
	}
}

// VALIDATES: two sources that want two values are reported, with a command that decides.
// PREVENTS: the last plugin taking a kernel value from another one unseen.
// MUTATION: remove the call of warnDefaultConflict in setDefault.
func TestDefaultConflictIsReported(t *testing.T) {
	s, recorder, logs := newReportingStore(t, newApplyBackend())
	_, err := s.setDefault(problemKeyDevice, "1", "profile:edge")
	require.NoError(t, err)
	_, err = s.setDefault(problemKeyDevice, "2", "profile:dsr")
	require.NoError(t, err)

	raised := recorder.issues(s.issues)
	require.Len(t, raised, 1)
	require.Equal(t, codeDoctorSysctlDefaultConflict, raised[0].Code)
	require.Equal(t, problemKeyDevice, raised[0].Subject)
	require.Contains(t, raised[0].Message, "profile:edge")
	require.Contains(t, raised[0].Message, "profile:dsr")
	require.Equal(t, "set sysctl setting "+problemKeyDevice+" value 2", raised[0].Fix)
	require.Contains(t, logs.String(), "code="+codeDoctorSysctlDefaultConflict)
}

// VALIDATES: a source that changes its own value, and a config value that wins over the
// defaults, are no problem.
// PREVENTS: a warning for each normal commit.
// MUTATION: drop the test on defaultSource, or the one on configValue, in setDefault.
func TestNormalDefaultChangesAreNotReported(t *testing.T) {
	s, recorder, logs := newReportingStore(t, newApplyBackend())
	_, err := s.setDefault(problemKeyDevice, "1", "profile:edge")
	require.NoError(t, err)
	_, err = s.setDefault(problemKeyDevice, "2", "profile:edge")
	require.NoError(t, err)

	s.entries[problemKeyDevice].configValue = "0"
	_, err = s.setDefault(problemKeyDevice, "1", "profile:dsr")
	require.NoError(t, err)

	require.Empty(t, recorder.issues(s.issues))
	require.NotContains(t, logs.String(), "level=WARN")
}

// VALIDATES: a payload that is not the JSON of its event is reported as a defect of Ze.
// PREVENTS: stale defaults that stay in the kernel with only an uncoded log line.
// MUTATION: return from the handler without warnUndecodedEvent.
func TestUndecodedEventIsReported(t *testing.T) {
	for _, eventType := range []string{
		sysctlevents.EventDefault, sysctlevents.EventSet,
		sysctlevents.EventClearProfileDefaults, sysctlevents.EventClearSourceDefaults,
	} {
		t.Run(eventType, func(t *testing.T) {
			s, recorder, logs := newReportingStore(t, newApplyBackend())
			bus := newFailingEmitBus("", nil)
			for _, unsubscribe := range subscribeSysctlEvents(bus, s, s.issues, s.log) {
				t.Cleanup(unsubscribe)
			}

			bus.deliver(sysctlevents.Namespace, eventType, "{")

			raised := recorder.issues(s.issues)
			require.Len(t, raised, 1)
			require.Equal(t, diagnostic.CodeDoctorInternalDefect, raised[0].Code)
			require.Contains(t, raised[0].Subject, eventType)
			require.Contains(t, logs.String(), "code="+diagnostic.CodeDoctorInternalDefect)
		})
	}
}

// VALIDATES: the answer of the kernel reaches the report of a key that another write changed.
// PREVENTS: a managed key that silently lost its value to a write of its `all` key.
// MUTATION: drop the call of warnWriteFailed after the write in reapplyManaged.
func TestRefusedReapplyIsReported(t *testing.T) {
	kernel := newApplyBackend()
	s, recorder, _ := newReportingStore(t, kernel)
	_, err := s.setDefault(problemKeyDevice, "1", "profile:edge")
	require.NoError(t, err)

	kernel.values[problemKeyDevice] = "2" // The kernel changed it with a write of the other key.
	kernel.refused[problemKeyDevice+"=1"] = true
	s.mu.Lock()
	s.reapplyManaged(problemKeyAll, "net.ipv4.conf.<iface>.arp_ignore")
	s.mu.Unlock()

	raised := recorder.issues(s.issues)
	require.Len(t, raised, 1)
	require.Equal(t, codeDoctorSysctlWriteFailed, raised[0].Code)
	require.Contains(t, raised[0].Message, problemKeyAll)
}
