// Design: docs/architecture/bfd.md -- one port, one socket per network instance

package transport

import (
	"errors"
	"strings"
	"testing"
)

// portReport is what warnPortShared raised.
type portReport struct{ code, subject, message, fix string }

func (r *portReport) RaiseError(code, subject, message, fix string, _ func(error)) error {
	*r = portReport{code, subject, message, fix}
	return nil
}

// VALIDATES: a port that stays open to other programs is raised with its code, the port, the
// cause and the restart that opens it again.
// PREVENTS: a risk that only the log tells of.
// MUTATION: drop the RaiseError call of warnPortShared.
func TestPortSharedIsRaised(t *testing.T) {
	var got portReport
	warnPortShared(&got, 4784, errors.New("bad file descriptor"))
	if got.code != PortSharedCode || got.subject != "udp port 4784" || got.fix != portSharedFix {
		t.Errorf("raised %+v, want code %s about udp port 4784 with fix %q", got, PortSharedCode, portSharedFix)
	}
	if !strings.Contains(got.message, "bad file descriptor") {
		t.Errorf("message = %q, want the cause in it", got.message)
	}
}

// VALIDATES: the reporter given to a pair of transports reaches both of them.
// PREVENTS: a report about the IPv6 socket that is lost.
// MUTATION: drop one call of Dual.SetIssueReporter.
func TestDualGivesItsReporterToBothTransports(t *testing.T) {
	reporter := &portReport{}
	pair := &Dual{V4: &UDP{}, V6: &UDP{}}
	pair.SetIssueReporter(reporter)
	if pair.V4.issues != reporter {
		t.Error("the IPv4 transport has no reporter")
	}
	if pair.V6.issues != reporter {
		t.Error("the IPv6 transport has no reporter")
	}
}
