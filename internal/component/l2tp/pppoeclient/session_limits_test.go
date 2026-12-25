// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- the reply limit before IPCP opens, and how a session ends
// Related: session.go -- credentialsTooLong, negotiateSession
// Related: lcp_opened.go -- reportFatalReject
// Related: connected_exchange_test.go -- the scripted peer

package pppoeclient

import (
	"bytes"
	"io"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	pppkernel "github.com/ze-software/ze/internal/component/l2tp/ppp/kernel"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// TestClientClosesLCPWhenTrafficCannotStop fails the IPv4 or the IPv6 discard
// while both NCPs are Opened and LCP closes.
//
// VALIDATES: RFC 1661 Section 5.5 and Section 4.1 (RXJ- in Opened): the
// Terminate-Ack, or the Terminate-Request, is sent all the same, and the
// session ends at once, because only closing the unit stops the traffic.
// PREVENTS: a peer left without the packet that closes LCP.
func TestClientClosesLCPWhenTrafficCannotStop(t *testing.T) {
	for _, tc := range []struct {
		name        string
		code, reply uint8
		data        []byte
	}{
		{name: "terminate-request", code: ppp.LCPTerminateRequest, reply: ppp.LCPTerminateAck},
		{name: "fatal-reject", code: ppp.LCPCodeReject, reply: ppp.LCPTerminateRequest, data: []byte{ppp.LCPConfigureRequest, 1, 0, 4}},
	} {
		for _, family := range []string{"ipv4", "ipv6"} {
			t.Run(tc.name+"-"+family, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					var v6 []pppkernel.NPMode
					w, s, done := ipcpIndependence(t, true, &v6)
					if family == "ipv4" {
						w.modeFailure = pppkernel.NPModeDrop
					} else {
						s.setIPv6Mode = func(pppkernel.NPMode) error { return io.ErrClosedPipe }
					}
					stop := make(chan struct{})
					defer close(stop)
					go keepaliveLoop(s, done, stop, slogutil.DiscardLogger())
					synctest.Wait()
					w.send(ppp.ProtoLCP, tc.code, 130, tc.data)
					reply := w.take(t, ppp.ProtoLCP, tc.reply)
					if tc.reply == ppp.LCPTerminateAck {
						if reply[3] != 130 {
							t.Fatalf("Terminate-Ack Identifier %d, want 130", reply[3])
						}
					}
					w.quiet(t)
					if !workerEnded(done) {
						t.Fatal("the session went on with traffic that cannot be stopped")
					}
				})
			})
		}
	}
}

// oneFatalReport fails the test unless log holds one warning, with the code of
// a peer problem, and the report bus holds one event of that code.
func oneFatalReport(t *testing.T, log string) {
	t.Helper()
	if got := strings.Count(log, "level=WARN"); got != 1 {
		t.Fatalf("%d warnings, want 1:\n%s", got, log)
	}
	if !strings.Contains(log, "code="+codePPPoEClientPeerPPP) {
		t.Fatalf("the warning carries no code %s:\n%s", codePPPoEClientPeerPPP, log)
	}
	events := 0
	issues := report.Errors(100)
	for i := range issues {
		if issues[i].Code == codePPPoEClientPeerPPP {
			events++
		}
	}
	if events != 1 {
		t.Fatalf("%d events of code %s, want 1", events, codePPPoEClientPeerPPP)
	}
}

// TestClientReportsAFatalRejectOnce Code-Rejects Configure-Request in each
// phase of a session.
//
// VALIDATES: one coded warning and one event in "ze show errors" for each ended
// session, whichever phase met the reject.
// PREVENTS: the reject reported with no code or event outside the network
// phase, and reported twice inside it.
func TestClientReportsAFatalRejectOnce(t *testing.T) {
	fatal := []byte{ppp.LCPConfigureRequest, 1, 0, 4}
	for _, tc := range []struct {
		name  string
		reach func(t *testing.T, w *connectedExchange, magic uint32)
	}{
		{"network", func(*testing.T, *connectedExchange, uint32) {}},
		{"ipcp-renegotiating", func(t *testing.T, w *connectedExchange, _ uint32) {
			w.send(ppp.ProtoIPCP, ppp.LCPTerminateAck, 1, nil)
			w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
		}},
		{"restart-lcp", func(t *testing.T, w *connectedExchange, _ uint32) {
			w.send(ppp.ProtoLCP, ppp.LCPConfigureRequest, 91, exchangePeerOptions(0))
			w.take(t, ppp.ProtoLCP, ppp.LCPConfigureRequest)
			w.take(t, ppp.ProtoLCP, ppp.LCPConfigureAck)
		}},
		{"restart-authentication", func(t *testing.T, w *connectedExchange, magic uint32) {
			w.openLCP(t, ppp.ProtoCHAP, magic)
		}},
		{"restart-ipcp", func(t *testing.T, w *connectedExchange, magic uint32) {
			w.openLCP(t, 0, magic)
			w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			synctest.Test(t, func(t *testing.T) {
				w := newConnectedExchange()
				s, initial := w.session(t)
				var log bytes.Buffer
				done, stop := make(chan struct{}), make(chan struct{})
				defer close(stop)
				go keepaliveLoop(s, done, stop, slog.New(slog.NewTextHandler(&log, nil)))
				synctest.Wait()
				tc.reach(t, w, initial.magic)
				w.send(ppp.ProtoLCP, ppp.LCPCodeReject, 131, fatal)
				if !workerEnded(done) {
					t.Fatal("the session went on after a reject LCP cannot work without")
				}
				oneFatalReport(t, log.String())
			})
		})
	}

	t.Run("initial-negotiation", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)
		synctest.Test(t, func(t *testing.T) {
			w := newConnectedExchange()
			s, _ := w.session(t)
			var log bytes.Buffer
			stop, ended := make(chan struct{}), make(chan struct{})
			defer close(stop)
			var err error
			go func() {
				defer close(ended)
				_, err = negotiateSession(&sessionLink{client: testClientProtocol(w)}, s.reader, s.cfg, stop,
					slog.New(slog.NewTextHandler(&log, nil)), nil)
			}()
			w.take(t, ppp.ProtoLCP, ppp.LCPConfigureRequest)
			w.send(ppp.ProtoLCP, ppp.LCPCodeReject, 132, fatal)
			if !workerEnded(ended) {
				t.Fatal("negotiation went on after a reject LCP cannot work without")
			}
			if err == nil {
				t.Fatal("negotiation succeeded")
			}
			oneFatalReport(t, log.String())
		})
	})
}

// TestClientRefusesCredentialsAboveTheReplyLimit authenticates with
// credentials whose packet is exactly 68 octets, and then 69, on a link that
// carries 68.
//
// VALIDATES: RFC 1661 Section 5 for PAP and CHAP: the packet at the limit is
// sent whole. One octet more sends nothing, and the error names the size, the
// limit and the setting to change.
// PREVENTS: credentials the peer cannot receive, which end in a timeout that
// names no cause.
func TestClientRefusesCredentialsAboveTheReplyLimit(t *testing.T) {
	for _, tc := range []struct {
		name         string
		proto        uint16
		peerMRU, mtu uint16
		fix          string
	}{
		{"pap-peer-mru", ppp.ProtoPAP, 68, 1492, "interface pppoe-client wan0 authentication username or password"},
		{"pap-own-mtu", ppp.ProtoPAP, 0, 68, "set interface pppoe-client wan0 mtu 69"},
		{"chap-peer-mru", ppp.ProtoCHAP, 68, 1492, "interface pppoe-client wan0 authentication username"},
		{"chap-own-mtu", ppp.ProtoCHAP, 0, 68, "set interface pppoe-client wan0 mtu 69"},
	} {
		for _, above := range []int{0, 1} {
			name := tc.name + "-at-limit"
			if above != 0 {
				name = tc.name + "-above"
			}
			t.Run(name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					w := newConnectedExchange()
					s, _ := w.session(t)
					cfg := s.cfg
					cfg.name, cfg.mtu = "wan0", tc.mtu
					// PAP: a header of 4, two length octets, and the values.
					cfg.username, cfg.password = "subscriber", strings.Repeat("p", 52+above)
					if tc.proto == ppp.ProtoCHAP {
						// CHAP: a header of 4, a length octet, 16 of digest, the name.
						cfg.username, cfg.password = strings.Repeat("u", 47+above), "secret"
					}
					stop, ended := make(chan struct{}), make(chan struct{})
					defer close(stop)
					var err error
					go func() {
						defer close(ended)
						var buf [ppp.MaxFrameBufLen]byte
						err = runClientAuth(w, s.reader, buf[:], lcpResult{authProto: tc.proto, peerMRU: tc.peerMRU, identifier: &s.lcpIdentifier},
							cfg, 1, stop, slogutil.DiscardLogger(), new(uint8))
					}()
					synctest.Wait()
					if above == 0 {
						code := uint8(1)
						if tc.proto == ppp.ProtoCHAP {
							w.send(ppp.ProtoCHAP, 1, 63, []byte{4, 9, 8, 7, 6})
							code = 2
						}
						if got := len(w.take(t, tc.proto, code)) - ppp.ProtoFieldLen; got != 68 {
							t.Fatalf("the packet is %d octets, want 68", got)
						}
						if workerEnded(ended) {
							t.Fatalf("authentication ended: %v", err)
						}
						return
					}
					w.quiet(t)
					if !workerEnded(ended) {
						t.Fatal("authentication went on with credentials the link cannot carry")
					}
					if err == nil {
						t.Fatal("authentication succeeded")
					}
					for _, want := range []string{"69 octets", "carries 68", tc.fix} {
						if !strings.Contains(err.Error(), want) {
							t.Fatalf("error %q does not name %q", err, want)
						}
					}
				})
			})
		}
	}
}

// TestClientRefusesPAPValuesAboveOneOctet authenticates over PAP with a value
// of 255 octets, and then with values of 200 characters that take 400.
//
// VALIDATES: RFC 1334 Section 2.2.1: Peer-ID-Length and Passwd-Length are one
// octet each. 255 octets are sent whole. More sends nothing, and the error
// names the leaf, the size, the limit and the command that changes it.
// PREVENTS: a length octet that wraps, so the peer reads a broken packet and
// refuses the login with no cause named.
func TestClientRefusesPAPValuesAboveOneOctet(t *testing.T) {
	longest := strings.Repeat("é", 127) + "a"
	above := strings.Repeat("é", 200)
	for _, tc := range []struct {
		name               string
		username, password string
		leaf               string // The refused leaf, empty when the request is sent.
	}{
		{name: "username-at-limit", username: longest, password: "secret"},
		{name: "password-at-limit", username: "subscriber", password: longest},
		{name: "username-above", username: above, password: "secret", leaf: "username"},
		{name: "password-above", username: "subscriber", password: above, leaf: "password"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newConnectedExchange()
				s, _ := w.session(t)
				cfg := s.cfg
				cfg.name, cfg.username, cfg.password = "wan0", tc.username, tc.password
				stop, ended := make(chan struct{}), make(chan struct{})
				defer close(stop)
				var err error
				go func() {
					defer close(ended)
					var buf [ppp.MaxFrameBufLen]byte
					err = runClientAuth(w, s.reader, buf[:], lcpResult{authProto: ppp.ProtoPAP, identifier: &s.lcpIdentifier},
						cfg, 1, stop, slogutil.DiscardLogger(), new(uint8))
				}()
				synctest.Wait()
				if tc.leaf == "" {
					want := append([]byte{byte(len(tc.username))}, tc.username...)
					want = append(want, byte(len(tc.password)))
					want = append(want, tc.password...)
					if got := w.take(t, ppp.ProtoPAP, 1)[6:]; !bytes.Equal(got, want) {
						t.Fatalf("PAP values % x, want % x", got, want)
					}
					return
				}
				w.quiet(t)
				if !workerEnded(ended) {
					t.Fatal("authentication went on with a value PAP cannot carry")
				}
				if err == nil {
					t.Fatal("authentication succeeded")
				}
				for _, want := range []string{
					"its " + tc.leaf + " is 400 octets and PAP carries at most 255\n",
					"\nfix: set interface pppoe-client wan0 authentication " + tc.leaf + " <shorter-" + tc.leaf + ">",
				} {
					if !strings.Contains(err.Error(), want) {
						t.Fatalf("error %q does not hold %q", err, want)
					}
				}
			})
		})
	}
}

// TestClientCredentialErrorEndsWithTheCommand refuses credentials for each
// limit that can stop them.
//
// VALIDATES: the last line of the error is one command, for the leaf whose
// change helps, and nothing else.
// PREVENTS: a fix line of prose that the operator cannot type.
func TestClientCredentialErrorEndsWithTheCommand(t *testing.T) {
	for _, tc := range []struct {
		name               string
		proto, replyMax    uint16
		username, password string
		fix                string
	}{
		{"pap-long-password", ppp.ProtoPAP, 68, "subscriber", strings.Repeat("p", 60), "authentication password <shorter-password>"},
		{"pap-long-username", ppp.ProtoPAP, 68, strings.Repeat("u", 60), "secret", "authentication username <shorter-username>"},
		{"chap", ppp.ProtoCHAP, 68, strings.Repeat("u", 60), strings.Repeat("p", 90), "authentication username <shorter-username>"},
		{"own-mtu", ppp.ProtoPAP, 100, strings.Repeat("u", 60), strings.Repeat("p", 60), "mtu 126"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := credentialsTooLong(tc.proto, tc.replyMax, sessionConfig{name: "wan0", mtu: 100, username: tc.username, password: tc.password})
			if err == nil {
				t.Fatal("the credentials were accepted")
			}
			lines := strings.Split(err.Error(), "\n")
			if got, want := lines[len(lines)-1], "fix: set interface pppoe-client wan0 "+tc.fix; got != want {
				t.Fatalf("last line %q, want %q", got, want)
			}
		})
	}
}

// TestClientRepliesFitItsOwnMTUBeforeIPCPOpens is TestClientRepliesFitItsOwnMTU
// for the first IPCP negotiation of a session.
//
// VALIDATES: RFC 2516 Section 7 with RFC 1661 Section 5: the client's MTU of
// 1492 reaches the first runIPCP of a session.
// PREVENTS: a reply too long for the PPPoE session before IPCP opened.
func TestClientRepliesFitItsOwnMTUBeforeIPCPOpens(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newConnectedExchange()
		s, _ := w.session(t)
		stop, ended := make(chan struct{}), make(chan struct{})
		defer func() {
			close(stop)
			<-ended
		}()
		go func() {
			defer close(ended)
			_, _ = negotiatePhases(w, s.reader, s.cfg, 0, nil, &s.ipcpIdentifier, stop, slogutil.DiscardLogger(),
				&s.lcpIdentifier, &s.papIdentifier, &s.ipcpCodeRejectID, nil) // The wire is the assertion.
		}()
		request := w.take(t, ppp.ProtoLCP, ppp.LCPConfigureRequest)
		w.send(ppp.ProtoLCP, ppp.LCPConfigureRequest, 91, nil) // No MRU, which means 1500, and no Magic-Number.
		w.take(t, ppp.ProtoLCP, ppp.LCPConfigureAck)
		w.send(ppp.ProtoLCP, ppp.LCPConfigureAck, request[3], request[6:])
		w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
		data := make([]byte, 1494)
		for _, tc := range []struct {
			proto       uint16
			code, reply uint8
		}{
			{ppp.ProtoLCP, ppp.LCPEchoRequest, ppp.LCPEchoReply},
			{ppp.ProtoLCP, 12, ppp.LCPCodeReject},
			{0x8099, 1, ppp.LCPProtocolReject},
		} {
			w.send(tc.proto, tc.code, 97, data)
			if got := len(w.take(t, ppp.ProtoLCP, tc.reply)) - ppp.ProtoFieldLen; got != 1492 {
				t.Fatalf("%s is %d octets, want 1492", ppp.LCPCodeName(tc.reply), got)
			}
		}
	})
}
