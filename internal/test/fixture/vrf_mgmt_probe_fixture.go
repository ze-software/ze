// Design: docs/functional-tests.md -- client probes for management listeners across network instances
// Related: register_vrf_mgmt_probe.go -- fixture registration
// Related: test/draft/plugin/vrf-mgmt-listener.ci -- Linux VRF functional test for SSH, web, gRPC, MCP, and looking glass

package fixture

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"time"

	gpb "github.com/openconfig/gnmi/proto/gnmi"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	zepb "github.com/ze-software/ze/api/proto"
	"github.com/ze-software/ze/internal/core/selfcert"
)

func vrfProbeGenCert(_ context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New("client/vrf-gen-cert needs <cert-path> <key-path> <ip>")
	}
	certPEM, keyPEM, err := selfcert.GenerateWebCertWithAddr(net.JoinHostPort(args[2], "0"))
	if err != nil {
		return fmt.Errorf("generate cert: %w", err)
	}
	if err := os.WriteFile(args[0], certPEM, 0o600); err != nil {
		return fmt.Errorf("write cert: %w", err)
	}
	if err := os.WriteFile(args[1], keyPEM, 0o600); err != nil {
		return fmt.Errorf("write key: %w", err)
	}
	return nil
}

func insecureProbeHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			DisableKeepAlives: true,
			TLSClientConfig: &tls.Config{
				MinVersion:         tls.VersionTLS12,
				InsecureSkipVerify: true, //nolint:gosec // self-signed test server certificate
			},
		},
	}
}

func vrfProbeHTTPSGet(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("client/vrf-https-get needs <url> <expected-substring>")
	}
	client := insecureProbeHTTPClient()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, args[0], http.NoBody)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck // test probe
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: status %s, body %q", args[0], resp.Status, string(body))
	}
	if !strings.Contains(string(body), args[1]) {
		return fmt.Errorf("GET %s: body does not contain %q", args[0], args[1])
	}
	return nil
}

func vrfProbeHTTPSCertIPs(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New("client/vrf-https-cert-ips needs <host:port> <must-have-ip> <must-not-have-ip>")
	}
	wantIP, err := netip.ParseAddr(args[1])
	if err != nil {
		return fmt.Errorf("parse must-have-ip: %w", err)
	}
	forbidIP, err := netip.ParseAddr(args[2])
	if err != nil {
		return fmt.Errorf("parse must-not-have-ip: %w", err)
	}
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 5 * time.Second},
		Config: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: true, //nolint:gosec // self-signed test server certificate
		},
	}
	rawConn, err := dialer.DialContext(ctx, "tcp", args[0])
	if err != nil {
		return err
	}
	defer rawConn.Close() //nolint:errcheck // test probe
	tlsConn, ok := rawConn.(*tls.Conn)
	if !ok {
		return errors.New("expected *tls.Conn")
	}
	certs := tlsConn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return errors.New("server presented no certificate")
	}
	seen := make(map[netip.Addr]bool, len(certs[0].IPAddresses))
	for _, ip := range certs[0].IPAddresses {
		if parsed, ok := netip.AddrFromSlice(ip); ok {
			seen[parsed.Unmap()] = true
		}
	}
	if !seen[wantIP] {
		return fmt.Errorf("certificate for %s missing expected IP SAN %s (got %v)", args[0], wantIP, certs[0].IPAddresses)
	}
	if seen[forbidIP] {
		return fmt.Errorf("certificate for %s leaked forbidden IP SAN %s (got %v)", args[0], forbidIP, certs[0].IPAddresses)
	}
	return nil
}

func vrfProbeMCPList(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("client/vrf-mcp-list needs <url> <bearer-token>")
	}
	payload := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, args[0], bytes.NewBufferString(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", "tools/list")
	req.Header.Set("Authorization", "Bearer "+args[1])

	client := insecureProbeHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck // test probe
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("POST %s: status %s, body %q", args[0], resp.Status, string(body))
	}
	if !strings.Contains(string(body), `"tools"`) {
		return fmt.Errorf("POST %s: response missing tools list: %q", args[0], string(body))
	}
	return nil
}

func vrfProbeGRPCExec(ctx context.Context, args []string) error {
	if len(args) != 4 {
		return errors.New("client/vrf-grpc-exec needs <host:port> <bearer-token> <command> <expected-substring>")
	}
	creds := credentials.NewTLS(&tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, //nolint:gosec // self-signed test server certificate
	})
	conn, err := grpc.NewClient(args[0], grpc.WithTransportCredentials(creds))
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // test probe

	callCtx, cancel := context.WithTimeout(
		metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+args[1]),
		5*time.Second,
	)
	defer cancel()

	client := zepb.NewZeServiceClient(conn)
	resp, err := client.Execute(callCtx, &zepb.CommandRequest{Command: args[2]})
	if err != nil {
		return fmt.Errorf("gRPC Execute %s: %w", args[0], err)
	}
	if !strings.Contains(string(resp.GetData()), args[3]) {
		return fmt.Errorf("gRPC Execute %s: output %q does not contain %q", args[0], string(resp.GetData()), args[3])
	}
	return nil
}

func vrfProbeTLSDenied(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("client/vrf-tls-denied needs <host:port>")
	}
	rawConn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", args[0])
	if err != nil {
		return fmt.Errorf("expected TCP accept before source-access close on %s: %w", args[0], err)
	}
	defer rawConn.Close() //nolint:errcheck // test probe
	_ = rawConn.SetDeadline(time.Now().Add(3 * time.Second))
	tlsConn := tls.Client(rawConn, &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, //nolint:gosec // verifying connection closes before TLS handshake
	})
	if err := tlsConn.HandshakeContext(ctx); err == nil {
		return fmt.Errorf("TLS handshake unexpectedly succeeded on denied source for %s", args[0])
	}
	return nil
}

func vrfProbeHTTPGet(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("client/vrf-http-get needs <url> <expected-substring>")
	}
	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, args[0], http.NoBody)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck // test probe
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: status %s, body %q", args[0], resp.Status, string(body))
	}
	if !strings.Contains(string(body), args[1]) {
		return fmt.Errorf("GET %s: body does not contain %q", args[0], args[1])
	}
	return nil
}

func vrfProbeGNMICap(ctx context.Context, args []string) error {
	if len(args) != 2 && len(args) != 3 {
		return errors.New("client/vrf-gnmi-cap needs <host:port> <secret> [insecure]")
	}
	var creds credentials.TransportCredentials
	if len(args) == 3 {
		if args[2] != "insecure" {
			return fmt.Errorf("client/vrf-gnmi-cap: third argument must be \"insecure\", got %q", args[2])
		}
		creds = insecure.NewCredentials()
	} else {
		creds = credentials.NewTLS(&tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: true, //nolint:gosec // self-signed test server certificate
		})
	}
	conn, err := grpc.NewClient(args[0], grpc.WithTransportCredentials(creds))
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // test probe

	callCtx, cancel := context.WithTimeout(
		metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+args[1]),
		5*time.Second,
	)
	defer cancel()

	client := gpb.NewGNMIClient(conn)
	resp, err := client.Capabilities(callCtx, &gpb.CapabilityRequest{})
	if err != nil {
		return fmt.Errorf("gNMI Capabilities %s: %w", args[0], err)
	}
	if resp.GetGNMIVersion() == "" {
		return fmt.Errorf("gNMI Capabilities %s: empty gNMI version", args[0])
	}
	return nil
}
