// Design: docs/architecture/api/commands.md -- ze pipe tests

//go:build ze_core

package main

import (
	"context"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/miekg/dns"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
)

func TestRunPipe(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want int
	}{
		{"no args", nil, 1},
		{"help", []string{"help"}, 0},
		{"dash-h", []string{"-h"}, 0},
		{"dash-dash-help", []string{"--help"}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := runPipe(tt.args); got != tt.want {
				t.Errorf("runPipe(%v) = %d, want %d", tt.args, got, tt.want)
			}
		})
	}
}

func TestRunPipeUnknownOperator(t *testing.T) {
	if got := runPipe([]string{"nosuchop"}); got != 1 {
		t.Errorf("runPipe(nosuchop) = %d, want 1", got)
	}
}

func TestRunPipeIntegerPrecision(t *testing.T) {
	restore := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		return nil, 0, "NOERROR", nil
	}))
	t.Cleanup(restore)

	const row = `{"bytes":18446744073709551615,"packets":9007199254740993}`
	const input = `{"rows":[` + row + `]}`
	for _, chain := range []string{"json compact", "ndjson", "resolve | origin | json compact", "select bytes packets | json compact"} {
		t.Run(chain, func(t *testing.T) {
			stdout, stderr, code := runPipeCaptured(t, input, strings.Fields(chain))
			want := "[" + row + "]\n"
			if chain == "ndjson" {
				want = row + "\n"
			}
			if code != 0 || stderr != "" || stdout != want {
				t.Fatalf("runPipe: code %d, stderr %q, stdout %q, want %q", code, stderr, stdout, want)
			}
		})
	}
}

func unsetEnvForTest(t *testing.T, key string) {
	t.Helper()
	prev, wasSet := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("unset %s: %v", key, err)
	}
	t.Cleanup(func() {
		var err error
		if wasSet {
			err = os.Setenv(key, prev)
		} else {
			err = os.Unsetenv(key)
		}
		if err != nil {
			t.Errorf("restore %s: %v", key, err)
		}
	})
}

func TestRunPipeResolveOfflineDNS(t *testing.T) {
	t.Run("refuses without DNS server using offline command fix", func(t *testing.T) {
		t.Setenv("ze.config.dir", t.TempDir())
		unsetEnvForTest(t, "ZE_CONFIG_DIR")
		unsetEnvForTest(t, "ze.system.name-server")
		unsetEnvForTest(t, "ZE_SYSTEM_NAME_SERVER")
		env.ResetCache()
		t.Cleanup(env.ResetCache)

		command.SetPTRResolver(nil)
		t.Cleanup(func() { command.SetPTRResolver(nil) })
		restoreDNS := network.RegisterDNSClient(nil)
		t.Cleanup(restoreDNS)

		stdout, stderr, code := runPipeCaptured(t, `{"ip":"192.0.2.1"}`, []string{"resolve"})
		if code != 1 || stdout != "" {
			t.Fatalf("unexpected result: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		for _, want := range []string{"no DNS server is configured", "ze --system-name-server", "pipe resolve"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("stderr = %q, want %q", stderr, want)
			}
		}
	})

	t.Run("honors ze.system.name-server env", func(t *testing.T) {
		var lc net.ListenConfig
		pc, err := lc.ListenPacket(t.Context(), "udp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen udp: %v", err)
		}
		done := make(chan struct{})
		t.Cleanup(func() {
			_ = pc.Close()
			<-done
		})
		go func() {
			defer close(done)
			buf := make([]byte, 512)
			for {
				n, addr, readErr := pc.ReadFrom(buf)
				if readErr != nil {
					return
				}
				var req dns.Msg
				if unpackErr := req.Unpack(buf[:n]); unpackErr != nil {
					continue
				}
				var resp dns.Msg
				resp.SetReply(&req)
				for _, q := range req.Question {
					if q.Qtype == dns.TypePTR && q.Name == "1.2.0.192.in-addr.arpa." {
						resp.Answer = append(resp.Answer, &dns.PTR{
							Hdr: dns.RR_Header{
								Name:   q.Name,
								Rrtype: dns.TypePTR,
								Class:  dns.ClassINET,
								Ttl:    60,
							},
							Ptr: "edge1.example.test.",
						})
					}
				}
				wire, packErr := resp.Pack()
				if packErr != nil {
					continue
				}
				if _, writeErr := pc.WriteTo(wire, addr); writeErr != nil {
					return
				}
			}
		}()

		t.Setenv("ze.config.dir", t.TempDir())
		unsetEnvForTest(t, "ZE_CONFIG_DIR")
		t.Setenv("ze.system.name-server", pc.LocalAddr().String()+" source-address auto")
		unsetEnvForTest(t, "ZE_SYSTEM_NAME_SERVER")
		env.ResetCache()
		t.Cleanup(env.ResetCache)

		command.SetPTRResolver(nil)
		t.Cleanup(func() { command.SetPTRResolver(nil) })
		restoreDNS := network.RegisterDNSClient(nil)
		t.Cleanup(restoreDNS)

		stdout, stderr, code := runPipeCaptured(t, `{"ip":"192.0.2.1"}`, []string{"resolve"})
		if code != 0 || stderr != "" {
			t.Fatalf("unexpected result: code=%d stderr=%q stdout=%q", code, stderr, stdout)
		}
		if !strings.Contains(stdout, "ip-name") || !strings.Contains(stdout, "edge1.example.test") {
			t.Fatalf("stdout = %q, want resolved ip-name edge1.example.test", stdout)
		}
	})
}
