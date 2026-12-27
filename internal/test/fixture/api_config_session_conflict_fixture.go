// Design: docs/architecture/api/architecture.md -- API config session delta auto-merge and HTTP 409 conflict functional fixture
// Related: register_api_config_session_conflict.go -- registers plugin/api-config-session-conflict
// Related: plugin_fixture_05.go -- concurrent REST config commit queueing fixture

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	conflictMarkerFile   = "conflict.ok"
	conflictMarkerText   = "OK: disjoint REST delta merged and overlapping REST delta refused with 409\n"
	conflictSessionsPath = "/config/sessions"
	conflictRunningPath  = "/config/running"
	conflictRouterIDNew  = "10.0.0.2"
	conflictDescMerged   = "merged-from-b"
	conflictDescWinner   = "winner-from-c"
	conflictDescStale    = "stale-from-d"
	conflictDescFullPath = "bgp peer peer1 description"
	conflictTypeStale    = "stale"
	conflictFixPrefix    = "fix:"
	conflictRESTTimeout  = 15 * time.Second
	conflictPollAttempts = 50
	conflictPollInterval = 200 * time.Millisecond
)

type conflictErrorItem struct {
	Path           string `json:"path"`
	Type           string `json:"type"`
	PreviousValue  string `json:"previous-value"`
	CommittedValue string `json:"committed-value"`
	YourValue      string `json:"your-value"`
}

type conflictErrorResponse struct {
	Status    string              `json:"status"`
	Error     string              `json:"error"`
	Conflicts []conflictErrorItem `json:"conflicts"`
}

type conflictRunningResponse struct {
	Status string `json:"status"`
	Data   struct {
		BGP struct {
			RouterID string `json:"router-id"`
			Peer     map[string]struct {
				Description string `json:"description"`
			} `json:"peer"`
		} `json:"bgp"`
	} `json:"data"`
}

type conflictRESTClient struct {
	base   string
	client *http.Client
}

func apiConfigSessionConflictFixture(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("api-config-session-conflict requires the REST port")
	}
	port, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("REST port %q: %w", args[0], err)
	}
	if err := os.Remove(conflictMarkerFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove stale %s: %w", conflictMarkerFile, err)
	}
	return Observe(ctx, "api-config-session-conflict", &sdk.Registration{}, func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := p12WaitPeersEOR(ctx, plugin, peerNameOne); err != nil {
			return err
		}
		return driveAPIConfigSessionConflict(ctx, port)
	})
}

func (c conflictRESTClient) do(ctx context.Context, method, path string, payload any) (int, []byte, error) {
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		body = strings.NewReader(string(encoded))
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", bearerSecret)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close() //nolint:errcheck // response body is read before returning
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, raw, nil
}

func (c conflictRESTClient) openSession(ctx context.Context) (string, error) {
	status, raw, err := c.do(ctx, http.MethodPost, conflictSessionsPath, nil)
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	if status >= http.StatusBadRequest {
		return "", fmt.Errorf("create session status=%d body=%s", status, raw)
	}
	var created struct {
		SessionID string `json:"session-id"`
	}
	if err := json.Unmarshal(raw, &created); err != nil {
		return "", fmt.Errorf("decode create session body=%s: %w", raw, err)
	}
	if created.SessionID == "" {
		return "", fmt.Errorf("create session returned empty session-id: %s", raw)
	}
	return created.SessionID, nil
}

func (c conflictRESTClient) setValue(ctx context.Context, sessionID string, path []string, value string) error {
	payload := map[string]any{
		fieldPath:  path,
		fieldValue: value,
	}
	status, raw, err := c.do(ctx, http.MethodPut, conflictSessionsPath+"/"+sessionID, payload)
	if err != nil {
		return fmt.Errorf("set session %s: %w", sessionID, err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("set session %s status=%d body=%s", sessionID, status, raw)
	}
	return nil
}

func (c conflictRESTClient) commitExpectOK(ctx context.Context, sessionID string) error {
	status, raw, err := c.do(ctx, http.MethodPost, conflictSessionsPath+"/"+sessionID+"/commit", nil)
	if err != nil {
		return fmt.Errorf("commit session %s: %w", sessionID, err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("commit session %s status=%d want 200 body=%s", sessionID, status, raw)
	}
	var resp struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return fmt.Errorf("decode commit response body=%s: %w", raw, err)
	}
	if resp.Status != statusCommitted {
		return fmt.Errorf("commit session %s status field=%q want %q", sessionID, resp.Status, statusCommitted)
	}
	return nil
}

func (c conflictRESTClient) runningConfig(ctx context.Context) (routerID, peerDesc string, err error) {
	status, raw, reqErr := c.do(ctx, http.MethodGet, conflictRunningPath, nil)
	if reqErr != nil {
		return "", "", fmt.Errorf("get running config: %w", reqErr)
	}
	if status != http.StatusOK {
		return "", "", fmt.Errorf("get running config status=%d body=%s", status, raw)
	}
	var running conflictRunningResponse
	if decErr := json.Unmarshal(raw, &running); decErr != nil {
		return "", "", fmt.Errorf("decode running config body=%s: %w", raw, decErr)
	}
	if running.Status != statusDone {
		return "", "", fmt.Errorf("running config status=%q want %q body=%s", running.Status, statusDone, raw)
	}
	return running.Data.BGP.RouterID, running.Data.BGP.Peer[peerNameOne].Description, nil
}

func driveAPIConfigSessionConflict(ctx context.Context, port int) error {
	client := conflictRESTClient{
		base:   "http://127.0.0.1:" + strconv.Itoa(port) + "/api/v1",
		client: &http.Client{Timeout: conflictRESTTimeout},
	}
	if !Poll(ctx, conflictPollAttempts, conflictPollInterval, func() bool {
		status, _, err := client.do(ctx, http.MethodGet, "/commands", nil)
		// refuse-by-default: guards Poll -- readiness barrier stays closed until REST answers 2xx
		return err == nil && status < http.StatusBadRequest
	}) {
		return errors.New("REST API did not become ready")
	}

	if err := verifyDisjointRESTAutoMerge(ctx, client); err != nil {
		return err
	}
	if err := verifyOverlappingRESTConflict(ctx, client); err != nil {
		return err
	}

	if err := os.WriteFile(conflictMarkerFile, []byte(conflictMarkerText), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", conflictMarkerFile, err)
	}
	fmt.Fprint(os.Stderr, conflictMarkerText) //nolint:errcheck // fixture progress line
	return nil
}

func verifyDisjointRESTAutoMerge(ctx context.Context, client conflictRESTClient) error {
	sessionA, err := client.openSession(ctx)
	if err != nil {
		return fmt.Errorf("open session A: %w", err)
	}
	sessionB, err := client.openSession(ctx)
	if err != nil {
		return fmt.Errorf("open session B: %w", err)
	}
	if err := client.setValue(ctx, sessionA, []string{namespaceBGP, fieldRouterID}, conflictRouterIDNew); err != nil {
		return fmt.Errorf("session A edit: %w", err)
	}
	if err := client.setValue(ctx, sessionB, []string{namespaceBGP, fieldPeer, peerNameOne, columnDescription}, conflictDescMerged); err != nil {
		return fmt.Errorf("session B edit: %w", err)
	}
	if err := client.commitExpectOK(ctx, sessionA); err != nil {
		return fmt.Errorf("commit session A: %w", err)
	}
	if err := client.commitExpectOK(ctx, sessionB); err != nil {
		return fmt.Errorf("commit session B (disjoint auto-merge): %w", err)
	}
	routerID, peerDesc, err := client.runningConfig(ctx)
	if err != nil {
		return err
	}
	if routerID != conflictRouterIDNew {
		return fmt.Errorf("merged running config router-id=%q want %q", routerID, conflictRouterIDNew)
	}
	if peerDesc != conflictDescMerged {
		return fmt.Errorf("merged running config peer1 description=%q want %q", peerDesc, conflictDescMerged)
	}
	return nil
}

func verifyOverlappingRESTConflict(ctx context.Context, client conflictRESTClient) error {
	sessionC, err := client.openSession(ctx)
	if err != nil {
		return fmt.Errorf("open session C: %w", err)
	}
	sessionD, err := client.openSession(ctx)
	if err != nil {
		return fmt.Errorf("open session D: %w", err)
	}
	descPath := []string{namespaceBGP, fieldPeer, peerNameOne, columnDescription}
	if err := client.setValue(ctx, sessionC, descPath, conflictDescWinner); err != nil {
		return fmt.Errorf("session C edit: %w", err)
	}
	if err := client.setValue(ctx, sessionD, descPath, conflictDescStale); err != nil {
		return fmt.Errorf("session D edit: %w", err)
	}
	if err := client.commitExpectOK(ctx, sessionC); err != nil {
		return fmt.Errorf("commit session C: %w", err)
	}

	// Overlapping stale commit MUST be refused with HTTP 409 Conflict even when force=true.
	status, raw, err := client.do(ctx, http.MethodPost, conflictSessionsPath+"/"+sessionD+"/commit", map[string]bool{"force": true})
	if err != nil {
		return fmt.Errorf("commit session D: %w", err)
	}
	if status != http.StatusConflict {
		return fmt.Errorf("session D commit status=%d want 409 body=%s", status, raw)
	}
	if err := validateConflictPayload(raw); err != nil {
		return err
	}

	// Refused session D MUST stay open for inspection and explicit discard.
	diffStatus, diffRaw, err := client.do(ctx, http.MethodGet, conflictSessionsPath+"/"+sessionD+"/diff", nil)
	if err != nil {
		return fmt.Errorf("diff session D after 409: %w", err)
	}
	if diffStatus != http.StatusOK {
		return fmt.Errorf("diff session D after 409 status=%d want 200 body=%s", diffStatus, diffRaw)
	}

	delStatus, delRaw, err := client.do(ctx, http.MethodDelete, conflictSessionsPath+"/"+sessionD, nil)
	if err != nil {
		return fmt.Errorf("discard session D after 409: %w", err)
	}
	if delStatus != http.StatusOK {
		return fmt.Errorf("discard session D after 409 status=%d want 200 body=%s", delStatus, delRaw)
	}

	routerID, peerDesc, err := client.runningConfig(ctx)
	if err != nil {
		return err
	}
	if routerID != conflictRouterIDNew {
		return fmt.Errorf("post-conflict running config router-id=%q want %q", routerID, conflictRouterIDNew)
	}
	if peerDesc != conflictDescWinner {
		return fmt.Errorf("post-conflict running config peer1 description=%q want %q", peerDesc, conflictDescWinner)
	}
	return nil
}

func validateConflictPayload(raw []byte) error {
	var body conflictErrorResponse
	if err := json.Unmarshal(raw, &body); err != nil {
		return fmt.Errorf("decode 409 conflict payload=%s: %w", raw, err)
	}
	if body.Status != statusError {
		return fmt.Errorf("409 status=%q want %q", body.Status, statusError)
	}
	if !strings.Contains(body.Error, conflictDescFullPath) {
		return fmt.Errorf("409 error missing path %q: %q", conflictDescFullPath, body.Error)
	}
	if !strings.Contains(body.Error, conflictFixPrefix) {
		return fmt.Errorf("409 error missing %q: %q", conflictFixPrefix, body.Error)
	}
	if len(body.Conflicts) != 1 {
		return fmt.Errorf("409 conflicts len=%d want 1 body=%s", len(body.Conflicts), raw)
	}
	item := body.Conflicts[0]
	if item.Path != conflictDescFullPath {
		return fmt.Errorf("conflict path=%q want %q", item.Path, conflictDescFullPath)
	}
	if item.Type != conflictTypeStale {
		return fmt.Errorf("conflict type=%q want %q", item.Type, conflictTypeStale)
	}
	if item.PreviousValue != conflictDescMerged {
		return fmt.Errorf("conflict previous-value=%q want %q", item.PreviousValue, conflictDescMerged)
	}
	if item.CommittedValue != conflictDescWinner {
		return fmt.Errorf("conflict committed-value=%q want %q", item.CommittedValue, conflictDescWinner)
	}
	if item.YourValue != conflictDescStale {
		return fmt.Errorf("conflict your-value=%q want %q", item.YourValue, conflictDescStale)
	}
	return nil
}
