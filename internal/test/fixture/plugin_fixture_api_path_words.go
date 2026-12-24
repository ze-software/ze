// Design: docs/guide/api.md -- config session path words and list-name refusal
// Related: register_api_path_words.go -- registers the three fixtures
// Related: plugin_fixture_01_api.go -- shared REST client helpers
// Related: plugin_fixture_config_refusal.go -- shared TLS gRPC client helper

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"strings"
	"time"

	gpb "github.com/openconfig/gnmi/proto/gnmi"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	zepb "github.com/ze-software/ze/api/proto"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	apiPathRADIUSOne       = "192.0.2.10"
	apiPathRADIUSTwo       = "198.51.100.10"
	apiPathTACACSOne       = "192.0.2.20"
	apiPathNSOne           = "192.0.2.53"
	apiPathNSTwo           = "198.51.100.53"
	apiPathNewPort         = "18120"
	apiPathListRefusal     = "system authentication tacacs server is a list, so it takes no value"
	apiPathListFix         = "fix: set system authentication tacacs server <address> <setting> <value>"
	apiPathNSListRefusal   = "system name-server is a list, so it takes no value"
	apiPathNSListFix       = "fix: set system name-server <address> <setting> <value>"
	nameServerSegment      = "name-server"
	sourceAddressLeaf      = "source-address"
	sourceAddressAutoValue = "auto"
)

func restConfigSessionServerEntry(ctx context.Context, plugin *sdk.Plugin, endpoint string) error {
	if !Poll(ctx, 20, 500*time.Millisecond, func() bool {
		return plugin01RESTReadyAt(ctx, endpoint)
	}) {
		return errors.New("REST API did not respond")
	}
	created, err := plugin01RESTAt(ctx, endpoint, http.MethodPost, "/config/sessions", nil)
	if err != nil {
		return err
	}
	sessionID, _ := created["session-id"].(string)
	if sessionID == "" {
		return fmt.Errorf("create session response=%v", created)
	}
	session := "/config/sessions/" + sessionID

	// AC-41: setting a value on a list name is refused with HTTP 400.
	listText, err := plugin01RESTRefusalAt(ctx, endpoint, http.MethodPut, session,
		map[string]any{fieldPath: []string{namespaceSystem, containerAuthentication, sourceTacacs, serverSegment}, fieldValue: apiPathTACACSOne})
	if err != nil {
		return err
	}
	if err := plugin01RefusalHolds("REST list name", listText, []string{apiPathListRefusal, apiPathListFix}, nil); err != nil {
		return err
	}
	nsListText, err := plugin01RESTRefusalAt(ctx, endpoint, http.MethodPut, session,
		map[string]any{fieldPath: []string{namespaceSystem, nameServerSegment}, fieldValue: apiPathNSOne})
	if err != nil {
		return err
	}
	if err := plugin01RefusalHolds("REST name-server list name", nsListText, []string{apiPathNSListRefusal, apiPathNSListFix}, nil); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: REST refused set on list name with HTTP 400") //nolint:errcheck // fixture progress line

	// AC-42: dotted string, empty word, dotted delete, and trailing slash are refused.
	dottedText, err := plugin01RESTRefusalAt(ctx, endpoint, http.MethodPut, session,
		map[string]any{fieldPath: dottedPathRouterID, fieldValue: addrPeerOne})
	if err != nil {
		return err
	}
	if err := plugin01RefusalHolds("REST dotted path", dottedText, []string{`path "bgp.router-id" is one text`, `fix: {"path":["bgp","router-id"],"value":"10.0.0.1"}`}, nil); err != nil {
		return err
	}
	emptyText, err := plugin01RESTRefusalAt(ctx, endpoint, http.MethodPut, session,
		map[string]any{fieldPath: []string{namespaceSystem, "", containerAuthentication}, fieldValue: "x"})
	if err != nil {
		return err
	}
	if !strings.Contains(emptyText, "empty word") {
		return fmt.Errorf("REST empty word refusal missing text: %q", emptyText)
	}
	dottedDelText, err := plugin01RESTRefusalAt(ctx, endpoint, http.MethodDelete, session+"/bgp.router-id", nil)
	if err != nil {
		return err
	}
	if err := plugin01RefusalHolds("REST dotted delete", dottedDelText, []string{"DELETE /api/v1/config/sessions/" + sessionID + "/bgp/router-id"}, nil); err != nil {
		return err
	}
	trailText, err := plugin01RESTRefusalAt(ctx, endpoint, http.MethodDelete, session+"/", nil)
	if err != nil {
		return err
	}
	if !strings.Contains(trailText, "empty word") {
		return fmt.Errorf("REST trailing slash refusal missing text: %q", trailText)
	}
	fmt.Fprintln(os.Stderr, "OK: REST refused dotted paths and empty words with HTTP 400") //nolint:errcheck // fixture progress line

	// AC-40: update one RADIUS server keyed by IP and delete the other, then commit.
	if _, err := plugin01RESTAt(ctx, endpoint, http.MethodPut, session,
		map[string]any{fieldPath: []string{namespaceSystem, containerAuthentication, mockRadius, serverSegment, apiPathRADIUSOne, leafPort}, fieldValue: apiPathNewPort}); err != nil {
		return err
	}
	if _, err := plugin01RESTAt(ctx, endpoint, http.MethodDelete, session+"/system/authentication/radius/server/"+apiPathRADIUSTwo, nil); err != nil {
		return err
	}
	if _, err := plugin01RESTAt(ctx, endpoint, http.MethodPut, session,
		map[string]any{fieldPath: []string{namespaceSystem, nameServerSegment, apiPathNSOne, sourceAddressLeaf}, fieldValue: sourceAddressAutoValue}); err != nil {
		return err
	}
	if _, err := plugin01RESTAt(ctx, endpoint, http.MethodDelete, session+"/system/name-server/"+apiPathNSTwo, nil); err != nil {
		return err
	}
	if _, err := plugin01RESTAt(ctx, endpoint, http.MethodPost, session+"/commit", nil); err != nil {
		return err
	}
	if err := checkRADIUSServerEntryRunning(ctx, plugin, "REST"); err != nil {
		return err
	}
	if err := checkNameServerEntryRunning(ctx, plugin, "REST"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: REST updated and deleted RADIUS and system name-server entries keyed by address") //nolint:errcheck // fixture progress line
	return nil
}

func grpcConfigSessionServerEntry(ctx context.Context, plugin *sdk.Plugin, address, certificate string) error {
	conn, err := configRefusalClient(address, certificate)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // Closing the client changes no completed assertion.
	ctx, cancel := context.WithTimeout(ctx, WaitBudget(70, 20*time.Second))
	defer cancel()
	ctx = metadata.AppendToOutgoingContext(ctx, "authorization", bearerSecret)
	client := zepb.NewZeConfigServiceClient(conn)
	if !Poll(ctx, WaitAttempts(40, plugin01PollDelay, 40), plugin01PollDelay, func() bool {
		_, err = client.GetRunningConfig(ctx, &zepb.Empty{})
		// refuse-by-default: guards Poll -- a completed RPC opens the listener readiness barrier; false keeps it closed.
		return err == nil
	}) {
		return fmt.Errorf("TLS gRPC config listener did not become ready: %w", err)
	}
	created, err := client.EnterSession(ctx, &zepb.Empty{})
	if err != nil {
		return err
	}
	id := created.GetSessionId()
	if id == "" {
		return errors.New("gRPC EnterSession returned no session ID")
	}

	// AC-41: setting a value on a list name is refused with InvalidArgument.
	_, err = client.SetConfig(ctx, &zepb.ConfigSetRequest{
		SessionId: id,
		Path:      []string{namespaceSystem, nameServerSegment},
		Value:     apiPathNSOne,
	})
	if err := requireInvalidArgContains("gRPC name-server list name", err, apiPathNSListRefusal, apiPathNSListFix); err != nil {
		return err
	}
	_, err = client.SetConfig(ctx, &zepb.ConfigSetRequest{
		SessionId: id,
		Path:      []string{namespaceSystem, containerAuthentication, sourceTacacs, serverSegment},
		Value:     apiPathTACACSOne,
	})
	if err := requireInvalidArgContains("gRPC list name", err, apiPathListRefusal, apiPathListFix); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: gRPC refused set on list name with InvalidArgument") //nolint:errcheck // fixture progress line

	// AC-42: single dotted word and empty word are refused with InvalidArgument.
	_, err = client.SetConfig(ctx, &zepb.ConfigSetRequest{SessionId: id, Path: []string{dottedPathRouterID}, Value: addrPeerOne})
	if err := requireInvalidArgContains("gRPC dotted set", err, `path "bgp.router-id" is one text`, `fix: path: "bgp" path: "router-id"`); err != nil {
		return err
	}
	_, err = client.DeleteConfig(ctx, &zepb.ConfigDeleteRequest{SessionId: id, Path: []string{dottedPathRouterID}})
	if err := requireInvalidArgContains("gRPC dotted delete", err, `path "bgp.router-id" is one text`, `fix: path: "bgp" path: "router-id"`); err != nil {
		return err
	}
	_, err = client.SetConfig(ctx, &zepb.ConfigSetRequest{SessionId: id, Path: []string{namespaceSystem, "", containerAuthentication}, Value: "x"})
	if err := requireInvalidArgContains("gRPC empty word", err, "empty word"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: gRPC refused dotted paths and empty words with InvalidArgument") //nolint:errcheck // fixture progress line

	// AC-40: update one RADIUS server keyed by IP and delete the other, then commit.
	if _, err := client.SetConfig(ctx, &zepb.ConfigSetRequest{
		SessionId: id,
		Path:      []string{namespaceSystem, containerAuthentication, mockRadius, serverSegment, apiPathRADIUSOne, leafPort},
		Value:     apiPathNewPort,
	}); err != nil {
		return err
	}
	if _, err := client.DeleteConfig(ctx, &zepb.ConfigDeleteRequest{
		SessionId: id,
		Path:      []string{namespaceSystem, containerAuthentication, mockRadius, serverSegment, apiPathRADIUSTwo},
	}); err != nil {
		return err
	}
	if _, err := client.SetConfig(ctx, &zepb.ConfigSetRequest{
		SessionId: id,
		Path:      []string{namespaceSystem, nameServerSegment, apiPathNSOne, sourceAddressLeaf},
		Value:     sourceAddressAutoValue,
	}); err != nil {
		return err
	}
	if _, err := client.DeleteConfig(ctx, &zepb.ConfigDeleteRequest{
		SessionId: id,
		Path:      []string{namespaceSystem, nameServerSegment, apiPathNSTwo},
	}); err != nil {
		return err
	}
	if _, err := client.CommitSession(ctx, &zepb.CommitRequest{SessionId: id}); err != nil {
		return err
	}
	if err := checkRADIUSServerEntryRunning(ctx, plugin, "gRPC"); err != nil {
		return err
	}
	if err := checkNameServerEntryRunning(ctx, plugin, "gRPC"); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "OK: gRPC updated and deleted RADIUS and system name-server entries keyed by address") //nolint:errcheck // fixture progress line
	return nil
}

func gnmiSetListNameRefusal(ctx context.Context, plugin *sdk.Plugin, address, certificate string) error {
	conn, err := configRefusalClient(address, certificate)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // Closing the client changes no completed assertion.
	ctx, cancel := context.WithTimeout(ctx, WaitBudget(70, 20*time.Second))
	defer cancel()
	ctx = metadata.AppendToOutgoingContext(ctx, "authorization", bearerSecret)
	client := gpb.NewGNMIClient(conn)
	if !Poll(ctx, WaitAttempts(40, plugin01PollDelay, 40), plugin01PollDelay, func() bool {
		_, err = client.Capabilities(ctx, &gpb.CapabilityRequest{})
		// refuse-by-default: guards Poll -- a completed RPC opens the listener readiness barrier; false keeps it closed.
		return err == nil
	}) {
		return fmt.Errorf("TLS gNMI listener did not become ready: %w", err)
	}
	beforeConfig, err := plugin01RequireDone(ctx, plugin, "show config running")
	if err != nil {
		return err
	}
	_, err = client.Set(ctx, &gpb.SetRequest{Update: []*gpb.Update{{
		Path: &gpb.Path{Elem: []*gpb.PathElem{
			{Name: namespaceSystem}, {Name: containerAuthentication}, {Name: sourceTacacs}, {Name: serverSegment},
		}},
		Val: &gpb.TypedValue{Value: &gpb.TypedValue_StringVal{StringVal: apiPathTACACSOne}},
	}}})
	if err := requireInvalidArgContains("gNMI list name", err, apiPathListRefusal, apiPathListFix); err != nil {
		return err
	}
	_, err = client.Set(ctx, &gpb.SetRequest{Update: []*gpb.Update{{
		Path: &gpb.Path{Elem: []*gpb.PathElem{
			{Name: namespaceSystem}, {Name: nameServerSegment},
		}},
		Val: &gpb.TypedValue{Value: &gpb.TypedValue_StringVal{StringVal: apiPathNSOne}},
	}}})
	if err := requireInvalidArgContains("gNMI name-server list name", err, apiPathNSListRefusal, apiPathNSListFix); err != nil {
		return err
	}
	afterConfig, err := plugin01RequireDone(ctx, plugin, "show config running")
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(beforeConfig, afterConfig) {
		return errors.New("refused gNMI list-name Set changed the running config")
	}
	fmt.Fprintln(os.Stderr, "OK: gNMI refused set on list name with InvalidArgument") //nolint:errcheck // fixture progress line
	return nil
}

func requireInvalidArgContains(label string, err error, want ...string) error {
	if err == nil {
		return fmt.Errorf("%s succeeded, want InvalidArgument", label)
	}
	if status.Code(err) != codes.InvalidArgument {
		return fmt.Errorf("%s status = %s, want InvalidArgument: %w", label, status.Code(err), err)
	}
	msg := status.Convert(err).Message()
	for _, piece := range want {
		if !strings.Contains(msg, piece) {
			return fmt.Errorf("%s refusal lacks %q: %q", label, piece, msg)
		}
	}
	return nil
}

func checkRADIUSServerEntryRunning(ctx context.Context, plugin *sdk.Plugin, surface string) error {
	running, err := plugin01RequireDone(ctx, plugin, "show config running")
	if err != nil {
		return err
	}
	raw, err := json.Marshal(running)
	if err != nil {
		return err
	}
	text := string(raw)
	if !strings.Contains(text, apiPathRADIUSOne) {
		return fmt.Errorf("%s commit did not keep %s: %s", surface, apiPathRADIUSOne, text)
	}
	if !strings.Contains(text, apiPathNewPort) {
		return fmt.Errorf("%s commit did not apply port %s to %s: %s", surface, apiPathNewPort, apiPathRADIUSOne, text)
	}
	if strings.Contains(text, apiPathRADIUSTwo) {
		return fmt.Errorf("%s commit did not delete %s: %s", surface, apiPathRADIUSTwo, text)
	}
	return nil
}

func checkNameServerEntryRunning(ctx context.Context, plugin *sdk.Plugin, surface string) error {
	running, err := plugin01RequireDone(ctx, plugin, "show config running")
	if err != nil {
		return err
	}
	raw, err := json.Marshal(running)
	if err != nil {
		return err
	}
	text := string(raw)
	if !strings.Contains(text, apiPathNSOne) {
		return fmt.Errorf("%s commit did not keep %s: %s", surface, apiPathNSOne, text)
	}
	if strings.Contains(text, apiPathNSTwo) {
		return fmt.Errorf("%s commit did not delete %s: %s", surface, apiPathNSTwo, text)
	}
	return nil
}
