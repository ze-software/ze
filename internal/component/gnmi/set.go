// Design: docs/architecture/api/architecture.md -- gNMI Set RPC
// Related: server.go -- gNMI server core
// gNMI Specification Section 3.4: Set RPC

package gnmi

import (
	"context"
	"errors"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	gpb "github.com/openconfig/gnmi/proto/gnmi"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/api"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// requiredConfigWriteOps returns the exact list of plugin.ConfigAuth*
// permissions required to execute req before opening a config session.
func requiredConfigWriteOps(req *gpb.SetRequest) []string {
	ops := make([]string, 0, 4)
	ops = append(ops, plugin.ConfigAuthEdit)
	hasWrite := len(req.GetUpdate()) > 0
	if !hasWrite {
		hasWrite = len(req.GetReplace()) > 0
	}
	if hasWrite {
		ops = append(ops, plugin.ConfigAuthSet)
	}
	if len(req.GetDelete()) > 0 {
		ops = append(ops, plugin.ConfigAuthDelete)
	}
	ops = append(ops, plugin.ConfigAuthCommit)
	return ops
}

// Set applies config modifications atomically via a ConfigSessionManager.
// All updates, replaces, and deletes in a single SetRequest are applied
// within one config session and committed together.
//
// Set authorizes every required config write permission via shared
// api.AuthorizeConfigWrite before entering a session. An unauthorized
// profile receives codes.PermissionDenied with running configuration unchanged.
// Committed sets record
// audit.ActionConfigCommit under audit.GNMI with the authenticated actor.
func (s *Server) Set(ctx context.Context, req *gpb.SetRequest) (*gpb.SetResponse, error) {
	if s.metrics != nil {
		s.metrics.requestsTotal.With("Set").Inc()
	}

	cc, ok := callerFromContext(ctx)
	if !ok {
		s.recordError("Set", codes.Unauthenticated)
		return nil, status.Error(codes.Unauthenticated, opererr.New(
			"unauthenticated gNMI Set request",
			"no authenticated caller identity was attached to this request",
			"authenticate with gNMI user credentials or shared secret before sending Set",
		).Error())
	}
	caller := cc.Caller

	if authErr := api.AuthorizeConfigWrite(caller, requiredConfigWriteOps(req)...); authErr != nil {
		s.recordError("Set", codes.PermissionDenied)
		return nil, status.Error(codes.PermissionDenied, opererr.New(
			"gNMI caller is not authorized to modify configuration",
			"the caller's authorization profile does not permit the requested configuration write operations",
			"grant the required config edit/set/delete/commit permissions in system authorization profile, or authenticate as an authorized user",
		).Error())
	}

	if s.sessions == nil {
		s.recordError("Set", codes.Unavailable)
		return nil, status.Error(codes.Unavailable, "config sessions not available")
	}

	total := len(req.GetDelete()) + len(req.GetReplace()) + len(req.GetUpdate())
	if total == 0 {
		s.recordError("Set", codes.InvalidArgument)
		return nil, status.Error(codes.InvalidArgument, "no operations in set request")
	}

	confirmed, force := gnmiCommitFlags(ctx)
	if confirmed {
		s.recordError("Set", codes.InvalidArgument)
		return nil, status.Error(codes.InvalidArgument, opererr.New(
			"confirmed commit is not supported over gNMI",
			"gNMI Set does not open an automatic rollback window; setting ze-commit-confirmed=true without rollback could lock out management access",
			"run 'commit confirmed <seconds>' over SSH or the web editor, or pass ze-commit-force=true for non-lockout risk warnings",
		).Error())
	}

	schema, err := s.configSchema()
	if err != nil {
		s.recordError("Set", codes.Unavailable)
		return nil, status.Error(codes.Unavailable, opererr.Wrap(err,
			"config schema not available",
			"gNMI Set cannot validate paths without the loaded YANG schema",
			"run ze doctor to inspect schema load errors",
		).Error())
	}

	sessionID, err := s.sessions.Enter(caller.Username)
	if err != nil {
		s.recordError("Set", codes.Internal)
		return nil, status.Error(codes.Internal, opererr.Wrap(err,
			"cannot create gNMI configuration session",
			"the daemon could not open an editing session for this gNMI Set request",
			"ze show doctor",
		).Error())
	}
	// Every way out but a commit discards the draft, a contained panic
	// included (panic_guard.go), so no failed Set leaves its edits behind.
	committed := false
	defer func() {
		if !committed {
			s.discardSession(ctx, caller.Username, sessionID)
		}
	}()

	results := make([]*gpb.UpdateResult, 0, total)

	for _, del := range req.GetDelete() {
		segments, pathErr := pathToSegments(schema, del)
		if pathErr != nil {
			s.recordError("Set", codes.InvalidArgument)
			return nil, status.Error(codes.InvalidArgument, opererr.Wrap(pathErr,
				"invalid gNMI delete path",
				"the delete path does not match the loaded YANG schema",
				"verify the path against show yang",
			).Error())
		}
		if len(segments) == 0 {
			s.recordError("Set", codes.InvalidArgument)
			return nil, status.Error(codes.InvalidArgument, "empty delete path")
		}
		deleteErr := s.sessions.DeleteSegments(caller.Username, sessionID, segments)
		if deleteErr != nil {
			s.recordError("Set", codes.InvalidArgument)
			return nil, status.Error(codes.InvalidArgument, opererr.Wrap(deleteErr,
				"delete "+pathString(segments)+" failed",
				"the configuration session rejected the delete operation",
				"inspect the active configuration with show configuration",
			).Error())
		}
		results = append(results, &gpb.UpdateResult{
			Path: del,
			Op:   gpb.UpdateResult_DELETE,
		})
	}

	for _, replace := range req.GetReplace() {
		if replaceErr := s.applyUpdate(schema, caller.Username, sessionID, replace); replaceErr != nil {
			s.recordError("Set", codes.InvalidArgument)
			return nil, replaceErr
		}
		results = append(results, &gpb.UpdateResult{
			Path: replace.GetPath(),
			Op:   gpb.UpdateResult_REPLACE,
		})
	}

	for _, update := range req.GetUpdate() {
		if updateErr := s.applyUpdate(schema, caller.Username, sessionID, update); updateErr != nil {
			s.recordError("Set", codes.InvalidArgument)
			return nil, updateErr
		}
		results = append(results, &gpb.UpdateResult{
			Path: update.GetPath(),
			Op:   gpb.UpdateResult_UPDATE,
		})
	}

	// Best-effort audit diff matching REST/gRPC; commit audit still records
	// with empty detail if Diff fails.
	detail, _ := s.sessions.Diff(&api.ConfigDiffRequest{ //nolint:errcheck // best-effort audit diff; matches REST/gRPC commit audit
		Username:  caller.Username,
		SessionID: sessionID,
	})

	remoteAddr := peerRemoteAddr(ctx)
	if remoteAddr == "" {
		remoteAddr = caller.RemoteAddr
	}
	account := caller.Username
	if s.config.AuthMode == zeconfig.GNMIAuthModeSecret || aaa.IsReservedName(account) {
		account = ""
	}
	commitErr := s.sessions.Commit(&api.ConfigCommitRequest{
		Username:  caller.Username,
		SessionID: sessionID,
		Origin: sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceGNMI, account, remoteAddr, false, false).
			WithLocalAddr(peerLocalAddr(ctx)).
			WithNetworkInstance(peerNetworkInstance(ctx)).
			WithForce(force),
	})
	if commitErr != nil {
		s.recordError("Set", codes.Aborted)
		if conflictErr, ok := errors.AsType[*api.ConfigConflictError](commitErr); ok {
			return nil, status.Error(codes.Aborted, opererr.New(
				conflictErr.Problem(),
				"the committed configuration changed while this gNMI Set was running, so applying the delta would overwrite another commit",
				"read the current configuration with gNMI Get and retry Set",
			).Error())
		}
		return nil, status.Errorf(codes.Aborted, "commit: %v", commitErr)
	}
	committed = true

	auditEntry := audit.Entry{
		Actor:      caller.Username,
		RemoteAddr: remoteAddr,
		Surface:    audit.GNMI,
		Action:     audit.ActionConfigCommit,
		Detail:     detail,
		Outcome:    audit.OutcomeSuccess,
	}
	s.recordAudit(auditEntry)

	ts := time.Now().UnixNano()
	if s.notifier != nil {
		s.notifySetResults(schema, req, ts)
	}

	return &gpb.SetResponse{
		Response:  results,
		Timestamp: ts,
	}, nil
}

// gnmiCommitFlags parses optional ze-commit-confirmed and ze-commit-force
// metadata entries strictly as "true" or "1". Any other value evaluates false.
func gnmiCommitFlags(ctx context.Context) (confirmed, force bool) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return false, false
	}
	return strictBoolMetadata(md, "ze-commit-confirmed"), strictBoolMetadata(md, "ze-commit-force")
}

func strictBoolMetadata(md metadata.MD, key string) bool {
	vals := md.Get(key)
	if len(vals) == 0 {
		return false
	}
	v := strings.TrimSpace(vals[0])
	return v == "true" || v == "1"
}

// applyUpdate sets a single path/value via the config session. The path and
// value are read together, as the CLI's `set` reads its tokens: a key leaf of
// the addressed entry is part of its address, so setting it names the key
// leaf twice and is refused, and nothing changes.
func (s *Server) applyUpdate(schema *zeconfig.Schema, username, sessionID string, update *gpb.Update) error {
	segments, err := pathToSegments(schema, update.GetPath())
	if err != nil {
		return status.Errorf(codes.InvalidArgument, "update path: %v", err)
	}
	if len(segments) == 0 {
		return status.Error(codes.InvalidArgument, "empty update path")
	}

	value, err := typedValueToString(update.GetVal())
	if err != nil {
		return status.Errorf(codes.InvalidArgument, "update value: %v", err)
	}
	if _, _, addrErr := zeconfig.WalkListEntryPath(schema, append(append([]string{}, segments...), value)); addrErr != nil {
		return status.Errorf(codes.InvalidArgument, "update path: %v", addrErr)
	}

	// The session refuses what the update carries (a list key outside its
	// type, a malformed path), so the client is told its argument is wrong. A
	// raw error reaches the client as Unknown. The refusal's own text is the
	// message, unprefixed, so its fix stays the last line.
	if err := s.sessions.SetSegments(username, sessionID, segments, value); err != nil {
		return status.Error(codes.InvalidArgument, updateRefusal(err, segments).Error())
	}
	return nil
}

// updateRefusal answers the operator error a refused update is sent back as. A
// value or key refusal is one already and is sent as built, so its own fix
// stays the last line; any other refusal of the session gets the path it was
// refused at and what the client does next.
func updateRefusal(err error, segments []string) *opererr.Error {
	if refusal, ok := errors.AsType[*opererr.Error](err); ok {
		return refusal
	}
	return opererr.Wrap(err,
		"gnmi set "+strings.Join(segments, " ")+": the update was refused",
		err.Error(),
		"send the Set again with a path and a value the schema accepts for "+strings.Join(segments, " "))
}

// typedValueToString extracts a string value from a gNMI TypedValue.
func typedValueToString(tv *gpb.TypedValue) (string, error) {
	if tv == nil {
		return "", nil
	}
	switch v := tv.Value.(type) {
	case *gpb.TypedValue_StringVal:
		return v.StringVal, nil
	case *gpb.TypedValue_IntVal:
		return textbuf.StringInt(v.IntVal), nil
	case *gpb.TypedValue_UintVal:
		return textbuf.StringUint(v.UintVal), nil
	case *gpb.TypedValue_BoolVal:
		if v.BoolVal {
			return "true", nil
		}
		return "false", nil
	case *gpb.TypedValue_JsonIetfVal:
		return string(v.JsonIetfVal), nil
	case *gpb.TypedValue_JsonVal:
		return string(v.JsonVal), nil
	default:
		return "", status.Error(codes.Unimplemented, "unsupported value encoding")
	}
}

func (s *Server) discardSession(_ context.Context, username, sessionID string) {
	_ = s.sessions.Discard(&api.ConfigDiscardRequest{
		Username:  username,
		SessionID: sessionID,
	})
}

// notifySetResults broadcasts change notifications for all paths modified by a Set.
func (s *Server) notifySetResults(schema *zeconfig.Schema, req *gpb.SetRequest, ts int64) {
	for _, del := range req.GetDelete() {
		s.notifier.Notify(&gpb.Notification{
			Timestamp: ts,
			Delete:    []*gpb.Path{del},
		})
	}
	for _, upd := range req.GetReplace() {
		s.notifier.Notify(&gpb.Notification{
			Timestamp: ts,
			Update:    []*gpb.Update{publishedUpdate(schema, upd)},
		})
	}
	for _, upd := range req.GetUpdate() {
		s.notifier.Notify(&gpb.Notification{
			Timestamp: ts,
			Update:    []*gpb.Update{publishedUpdate(schema, upd)},
		})
	}
}

// publishedUpdate answers the update a change notification carries for upd,
// which one client set and every subscriber receives: a value written at a
// ze:sensitive leaf goes out in its $9$ form (zeconfig.SecretValueAtPath),
// never as the client sent it; every other value goes out as sent. Set has
// already applied upd, so its path and value convert; should either fail
// here, the value goes out as the mask placeholder rather than as sent.
func publishedUpdate(schema *zeconfig.Schema, upd *gpb.Update) *gpb.Update {
	masked := &gpb.Update{Path: upd.GetPath(), Val: &gpb.TypedValue{
		Value: &gpb.TypedValue_StringVal{StringVal: zeconfig.SecretDataPlaceholder},
	}}
	segments, err := pathToSegments(schema, upd.GetPath())
	if err != nil {
		return masked
	}
	value, err := typedValueToString(upd.GetVal())
	if err != nil {
		return masked
	}
	published := zeconfig.SecretValueAtPath(schema, segments, value)
	if published == value {
		return &gpb.Update{Path: upd.GetPath(), Val: upd.GetVal()}
	}
	return &gpb.Update{Path: upd.GetPath(), Val: &gpb.TypedValue{
		Value: &gpb.TypedValue_StringVal{StringVal: published},
	}}
}
