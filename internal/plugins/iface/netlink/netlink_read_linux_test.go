//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- a kernel read that failed while Ze runs
// Related: monitor_report_linux.go -- raiseNetlinkRead
// Related: monitor_linux.go -- resolveAddrLink
// Related: address_watch_linux.go -- reportEnded

package ifacenetlink

import (
	"slices"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// netlinkReads answers the events of codeDoctorIfaceNetlinkRead on the report bus.
func netlinkReads() []report.Issue {
	return slices.DeleteFunc(report.Errors(0), func(issue report.Issue) bool {
		return issue.Code != codeDoctorIfaceNetlinkRead
	})
}

func requireOneNetlinkRead(t *testing.T, subject, cause string) {
	t.Helper()
	reads := netlinkReads()
	if len(reads) != 1 {
		t.Fatalf("%d events of %s, want 1: %+v", len(reads), codeDoctorIfaceNetlinkRead, reads)
	}
	if reads[0].Subject != subject || !strings.Contains(reads[0].Message, cause) || reads[0].Fix != fixNetlinkRead {
		t.Fatalf("event %+v, want subject %q, cause %q and fix %q", reads[0], subject, cause, fixNetlinkRead)
	}
}

// VALIDATES: an address watch whose subscription closed raises one event with the kernel's
// error, however often it ends within a minute.
// PREVENTS: a kernel that drops messages again and again, which ze show doctor does not mention.
//
// MUTATION: remove the raiseNetlinkRead call from reportEnded.
func TestEndedAddressWatchIsReported(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	if diagnostic.Lookup(codeDoctorIfaceNetlinkRead) == nil {
		t.Fatalf("%s has no description", codeDoctorIfaceNetlinkRead)
	}
	if !slices.Contains(diagnostic.EventCodes(), codeDoctorIfaceNetlinkRead) {
		t.Fatalf("%s is no event code", codeDoctorIfaceNetlinkRead)
	}
	w := newAddressWatch()
	w.recordFailure(unix.ENOBUFS)
	w.reportEnded()
	w.reportEnded()
	requireOneNetlinkRead(t, readSubjectAddressTable, unix.ENOBUFS.Error())
}

// VALIDATES: an address whose network instance the kernel did not give raises one event, and an
// address of a link that is gone raises none.
// PREVENTS: an address in the wrong instance with no finding, and a finding for a deleted link.
//
// MUTATION: remove the raiseNetlinkRead call from resolveAddrLink, or its check for
// netlink.LinkNotFoundError.
func TestUnreadInstanceOfAddressIsReported(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	m, _, kernel := newInstanceMonitor(redIndex)
	tellLink(m, unix.RTM_NEWLINK, kernel[redIndex])
	tellLink(m, unix.RTM_NEWLINK, kernel[memberIndex])

	m.linkByIndex = func(int) (netlink.Link, error) { return nil, netlink.LinkNotFoundError{} }
	m.handleAddrUpdate(gatewayAddr(memberIndex))
	if reads := netlinkReads(); len(reads) != 0 {
		t.Fatalf("a deleted link raised %+v", reads)
	}

	m.linkByIndex = func(int) (netlink.Link, error) { return nil, unix.ENOBUFS }
	m.handleAddrUpdate(gatewayAddr(memberIndex))
	m.handleAddrUpdate(gatewayAddr(memberIndex))
	requireOneNetlinkRead(t, readSubjectAddressInstance, unix.ENOBUFS.Error())
}
