// Design: docs/functional-tests.md -- daemon, VPP stub, SSH CLI, and REST API rig for VPP telemetry functional tests.
// Related: vpp_telemetry_groups.go -- AC-1..AC-8 scenario steps executed over this rig.
// Related: vpp_telemetry_groups_prom.go -- Prometheus exposition parser and show vpp payload assertions.
// Related: misc_fixture_vpp.go -- shared VPP stub launch and scratch path helpers.

package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/internal/core/textbuf"
)

type vppTelRESTWarning struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Subject  string `json:"subject"`
	Message  string `json:"message"`
	Fix      string `json:"fix"`
}

type vppTelRESTVerifyResp struct {
	Valid    bool                `json:"valid"`
	Warnings []vppTelRESTWarning `json:"warnings"`
}

type vppTelRESTExecResp struct {
	Status string          `json:"status"`
	Data   json.RawMessage `json:"data"`
	Error  string          `json:"error"`
}

type vppTelStartSpec struct {
	prefix      string
	dir         string
	apiSocket   string
	statsSocket string
	stubLog     string
	stubArgs    []string
	config      string
	promPort    int
	restPort    int
}

type vppTelConfigEdit struct {
	path  []string
	value string
}

// vppTelDaemonRig owns one running ze daemon (and optional VPP stub) for a
// single sub-scenario of the VPP telemetry functional test.
type vppTelDaemonRig struct {
	dir         string
	apiSocket   string
	statsSocket string
	stubLog     string
	sshAddrFile string
	metricsURL  string
	restBaseURL string
	diskEnv     []string
	ze          *fixtureProcess
	stub        *fixtureProcess
	httpClient  *http.Client
}

func startVPPTelRig(ctx context.Context, spec *vppTelStartSpec) (rig *vppTelDaemonRig, stop func(), err error) {
	var cleanups []func()
	stopAll := func() {
		for _, cleanup := range slices.Backward(cleanups) {
			cleanup()
		}
	}
	defer func() {
		if err != nil {
			stopAll()
		}
	}()

	dir := spec.dir
	if dir == "" {
		dir, _, _, err = vppWorkPaths(spec.prefix)
		if err != nil {
			return nil, nil, err
		}
		cleanups = append(cleanups, func() { os.RemoveAll(dir) }) //nolint:errcheck // fixture cleanup
	}

	rig = &vppTelDaemonRig{
		dir:         dir,
		apiSocket:   spec.apiSocket,
		statsSocket: spec.statsSocket,
		stubLog:     spec.stubLog,
		sshAddrFile: filepath.Join(dir, "ssh.addr"),
		httpClient:  &http.Client{Timeout: WaitBudget(40, 10*time.Second)},
	}
	if spec.promPort > 0 {
		var u textbuf.Buffer
		rig.metricsURL = u.Str("http://").Str(addrLoopback).Byte(':').Int(int64(spec.promPort)).Str("/metrics").String()
	}
	if spec.restPort > 0 {
		var u textbuf.Buffer
		rig.restBaseURL = u.Str("http://").Str(addrLoopback).Byte(':').Int(int64(spec.restPort)).Str("/api/v1").String()
	}

	if spec.apiSocket != "" {
		stub, stubErr := startVPPStub(ctx, spec.apiSocket, spec.stubLog, vppTelStubDeadline, spec.stubArgs...)
		if stubErr != nil {
			return nil, nil, stubErr
		}
		rig.stub = stub
		cleanups = append(cleanups, func() { stopFixtureProcess(stub, 2*time.Second) })
		if !waitForFile(ctx, spec.apiSocket, WaitAttempts(15, vppTelPollDelay, 100), vppTelPollDelay) {
			return nil, nil, errors.New("VPP stub API socket did not appear")
		}
		if spec.statsSocket != "" {
			if !waitForFile(ctx, spec.statsSocket, WaitAttempts(15, vppTelPollDelay, 100), vppTelPollDelay) {
				return nil, nil, errors.New("VPP stub stats socket did not appear")
			}
		}
	}

	configPath := filepath.Join(dir, "ze.conf")
	if err := os.WriteFile(configPath, []byte(spec.config), 0o600); err != nil {
		return nil, nil, fmt.Errorf("write config %s: %w", configPath, err)
	}
	diskEnv := daemonEnvironment(os.Environ(), dir, daemonStoreDisk)
	rig.diskEnv = diskEnv
	initEnv := childEnvironment(diskEnv, map[string]string{vppEnvXDGDataHome: dir})

	initInput := vppForwardingShowUser + "\n" + valueSecret + "\n127.0.0.1\n2222\n\n"
	if code, stdout, stderr, runErr := runCaptured(ctx, initEnv, initInput, "ze", argInit); runErr != nil {
		return nil, nil, fmt.Errorf("ze init: %w", runErr)
	} else if code != 0 {
		return nil, nil, fmt.Errorf("ze init exited %d: %s%s", code, stdout, stderr)
	}
	storeCfgName, err := resolveVPPTelStoreConfigName(dir)
	if err != nil {
		return nil, nil, err
	}
	if code, stdout, stderr, runErr := runCaptured(ctx, initEnv, "", "ze", argConfig, "import", "--yes", "--name", storeCfgName, configPath); runErr != nil {
		return nil, nil, fmt.Errorf("ze config import: %w", runErr)
	} else if code != 0 {
		return nil, nil, fmt.Errorf("ze config import exited %d: %s%s", code, stdout, stderr)
	}

	readyFile := filepath.Join(dir, "daemon.ready")
	daemonEnv := childEnvironment(diskEnv, map[string]string{
		vppEnvXDGDataHome: dir,
		envSSHEphemeral:   rig.sshAddrFile,
		envReadyFile:      readyFile,
		envLogVPP:         logLevelInfo,
		envLogBGP:         logLevelWarn,
	})
	ze, err := startFixtureProcess(ctx, daemonEnv, "ze", "start")
	if err != nil {
		return nil, nil, err
	}
	rig.ze = ze
	cleanups = append(cleanups, func() { stopFixtureProcess(ze, 5*time.Second) })

	for _, file := range []string{readyFile, rig.sshAddrFile} {
		if !waitForFile(ctx, file, WaitAttempts(30, vppTelPollDelay, 250), vppTelPollDelay) {
			return nil, nil, fmt.Errorf("ze did not write %s (output=%s)", file, ze.output.String())
		}
	}

	if rig.restBaseURL != "" {
		if err := rig.awaitRESTReady(ctx); err != nil {
			return nil, nil, err
		}
	}
	return rig, stopAll, nil
}

func resolveVPPTelStoreConfigName(dir string) (string, error) {
	store, err := storage.OpenReadOnly(dir, dir)
	if err != nil {
		return "", fmt.Errorf("open initialized store %s: %w", dir, err)
	}
	defer func() { _ = store.Close() }()
	name, err := resolve.DefaultConfig(store)
	if err != nil {
		return "", fmt.Errorf("resolve default config name in %s: %w", dir, err)
	}
	return name, nil
}

func (rig *vppTelDaemonRig) askSSH(ctx context.Context, line string, allowedCodes ...int) (string, error) {
	address, err := os.ReadFile(rig.sshAddrFile) //nolint:gosec // fixture-owned ephemeral SSH address file
	if err != nil {
		return "", err
	}
	host, port, err := net.SplitHostPort(strings.TrimSpace(string(address)))
	if err != nil {
		return "", fmt.Errorf("parse SSH address %q: %w", address, err)
	}
	cliEnv := childEnvironment(rig.diskEnv, map[string]string{
		vppEnvXDGDataHome: rig.dir,
		envSSHHost:        host,
		envSSHPort:        port,
		envSSHUsername:    vppForwardingShowUser,
		envSSHPassword:    valueSecret,
	})
	code, stdout, stderr, err := runCaptured(ctx, cliEnv, "", "ze", "cli", "-c", line)
	if err != nil {
		return "", fmt.Errorf("ssh %q: %w", line, err)
	}
	if code != 0 {
		if !slices.Contains(allowedCodes, code) {
			return "", fmt.Errorf("ssh %q exited %d: %s%s", line, code, stdout, stderr)
		}
	}
	return stdout, nil
}

func (rig *vppTelDaemonRig) doctorFindings(ctx context.Context) ([]map[string]any, error) {
	raw, err := rig.askSSH(ctx, vppTelCmdShowDoctorJSON, 1)
	if err != nil {
		return nil, err
	}
	return wedgedRows(raw, "diagnostics")
}

func (rig *vppTelDaemonRig) awaitDoctorFinding(ctx context.Context, code, wantFix string) error {
	var lastRows []map[string]any
	var lastErr error
	ok := Poll(ctx, WaitAttempts(15, vppTelCLIPollDelay, 100), vppTelCLIPollDelay, func() bool {
		rows, err := rig.doctorFindings(ctx)
		if err != nil {
			lastErr = err
			return false
		}
		lastErr = nil
		lastRows = rows
		found := wedgedFinding(rows, code, true)
		if found == nil {
			return false
		}
		fix, _ := found["fix"].(string)
		return strings.Contains(fix, wantFix)
	})
	if ok {
		return nil
	}
	if lastErr != nil {
		return fmt.Errorf("poll show doctor for %s: %w", code, lastErr)
	}
	return fmt.Errorf("show doctor never reported %s with fix %q: %v", code, wantFix, lastRows)
}

func (rig *vppTelDaemonRig) awaitRESTReady(ctx context.Context) error {
	var lastErr error
	ok := Poll(ctx, WaitAttempts(20, vppTelPollDelay, 150), vppTelPollDelay, func() bool {
		_, err := rig.restRequest(ctx, http.MethodGet, "/commands", nil)
		lastErr = err
		// refuse-by-default: guards awaitRESTReady -- false retries until REST listener is bound; lastErr is returned on timeout.
		return err == nil
	})
	if ok {
		return nil
	}
	return fmt.Errorf("REST API at %s did not become ready: %w", rig.restBaseURL, lastErr)
}

func (rig *vppTelDaemonRig) restRequest(ctx context.Context, method, path string, body any) ([]byte, error) {
	var reader io.Reader = http.NoBody
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, rig.restBaseURL+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+vppForwardingShowUser+":"+valueSecret)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := rig.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck // response body read to completion
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 {
		return nil, fmt.Errorf("%s %s: HTTP %s: %s", method, path, resp.Status, strings.TrimSpace(string(raw)))
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s %s: HTTP %s: %s", method, path, resp.Status, strings.TrimSpace(string(raw)))
	}
	return raw, nil
}

func (rig *vppTelDaemonRig) restExecute(ctx context.Context, command string) (json.RawMessage, error) {
	raw, err := rig.restRequest(ctx, http.MethodPost, "/execute", map[string]any{"command": command})
	if err != nil {
		return nil, err
	}
	var resp vppTelRESTExecResp
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("decode REST execute response: %w (%s)", err, string(raw))
	}
	if resp.Status != "done" {
		return nil, fmt.Errorf("REST execute %q status=%q error=%q", command, resp.Status, resp.Error)
	}
	return resp.Data, nil
}

func (rig *vppTelDaemonRig) restEditVerifyAndCommit(ctx context.Context, edits []vppTelConfigEdit) (vppTelRESTVerifyResp, error) {
	createdRaw, err := rig.restRequest(ctx, http.MethodPost, "/config/sessions", nil)
	if err != nil {
		return vppTelRESTVerifyResp{}, fmt.Errorf("create REST config session: %w", err)
	}
	var created struct {
		SessionID string `json:"session-id"`
	}
	if err := json.Unmarshal(createdRaw, &created); err != nil {
		return vppTelRESTVerifyResp{}, fmt.Errorf("decode session create: %w", err)
	}
	if created.SessionID == "" {
		return vppTelRESTVerifyResp{}, fmt.Errorf("empty session-id in %s", string(createdRaw))
	}

	sessionPath := "/config/sessions/" + created.SessionID
	for _, edit := range edits {
		if _, err := rig.restRequest(ctx, http.MethodPut, sessionPath, map[string]any{
			fieldPath: edit.path,
			"value":   edit.value,
		}); err != nil {
			return vppTelRESTVerifyResp{}, fmt.Errorf("PUT %v=%q: %w", edit.path, edit.value, err)
		}
	}

	verifyRaw, err := rig.restRequest(ctx, http.MethodPost, sessionPath+"/verify", nil)
	if err != nil {
		return vppTelRESTVerifyResp{}, fmt.Errorf("POST %s/verify: %w", sessionPath, err)
	}
	var verifyResp vppTelRESTVerifyResp
	if err := json.Unmarshal(verifyRaw, &verifyResp); err != nil {
		return vppTelRESTVerifyResp{}, fmt.Errorf("decode verify response (%s): %w", string(verifyRaw), err)
	}

	commitRaw, err := rig.restRequest(ctx, http.MethodPost, sessionPath+"/commit", nil)
	if err != nil {
		return verifyResp, fmt.Errorf("POST %s/commit: %w", sessionPath, err)
	}
	var commitResp struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(commitRaw, &commitResp); err != nil {
		return verifyResp, fmt.Errorf("decode commit response (%s): %w", string(commitRaw), err)
	}
	if commitResp.Status != "committed" {
		return verifyResp, fmt.Errorf("commit status = %q, want committed (%s)", commitResp.Status, string(commitRaw))
	}
	return verifyResp, nil
}
