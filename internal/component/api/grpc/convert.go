// Design: docs/architecture/api/architecture.md -- proto/domain conversion helpers

package grpc

import (
	"encoding/json"

	zepb "github.com/ze-software/ze/api/proto"
	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/component/command"
)

func fromProtoExecuteRequest(pb *zepb.CommandRequest, caller api.CallerIdentity) (*api.ExecuteRequest, error) {
	if err := api.ValidateParams(pb.GetParams()); err != nil {
		return nil, err
	}
	return &api.ExecuteRequest{Caller: caller, Command: pb.GetCommand(), Params: pb.GetParams(), Pipe: fromProtoPipe(pb.GetPipe())}, nil
}

func fromProtoStreamRequest(pb *zepb.CommandRequest, caller api.CallerIdentity) (*api.StreamRequest, error) {
	if err := api.ValidateParams(pb.GetParams()); err != nil {
		return nil, err
	}
	return &api.StreamRequest{Caller: caller, Command: pb.GetCommand(), Params: pb.GetParams(), Pipe: fromProtoPipe(pb.GetPipe())}, nil
}

// fromProtoPipe answers the request's pipe list as the engine takes it. The
// engine judges each name and quotes each word (command.WritePipeList).
func fromProtoPipe(pipe []*zepb.PipeOperation) []command.PipeListElement {
	if len(pipe) == 0 {
		return nil
	}
	chain := make([]command.PipeListElement, len(pipe))
	for i, operation := range pipe {
		chain[i] = command.PipeListElement{Name: operation.GetName(), Args: operation.GetArgs()}
	}
	return chain
}

func fromProtoListCommandsRequest(pb *zepb.ListCommandsRequest) *api.ListCommandsRequest {
	return &api.ListCommandsRequest{Prefix: pb.GetPrefix()}
}

func fromProtoDescribeCommandRequest(pb *zepb.DescribeCommandRequest) *api.DescribeCommandRequest {
	return &api.DescribeCommandRequest{Path: pb.GetPath()}
}

func fromProtoConfigSetRequest(pb *zepb.ConfigSetRequest, username string) *api.ConfigSetRequest {
	return &api.ConfigSetRequest{
		Username:  username,
		SessionID: pb.GetSessionId(),
		Path:      pb.GetPath(),
		Value:     pb.GetValue(),
	}
}

func fromProtoSessionRequest(pb *zepb.SessionRequest, username string) *api.ConfigDiffRequest {
	return &api.ConfigDiffRequest{
		Username:  username,
		SessionID: pb.GetSessionId(),
	}
}

func fromProtoCommitRequest(pb *zepb.CommitRequest, username string) *api.ConfigCommitRequest {
	return &api.ConfigCommitRequest{
		Username:  username,
		SessionID: pb.GetSessionId(),
	}
}

func fromProtoVerifyRequest(pb *zepb.SessionRequest, username string) *api.ConfigVerifyRequest {
	return &api.ConfigVerifyRequest{
		Username:  username,
		SessionID: pb.GetSessionId(),
	}
}

func verifyResultToProto(res *api.ConfigVerifyResult) *zepb.VerifyResponse {
	if res == nil {
		return &zepb.VerifyResponse{}
	}
	out := &zepb.VerifyResponse{Valid: res.Valid}
	if len(res.Warnings) > 0 {
		out.Warnings = make([]*zepb.VerifyWarning, len(res.Warnings))
		for i, w := range res.Warnings {
			out.Warnings[i] = &zepb.VerifyWarning{
				Code:     w.Code,
				Severity: w.Severity,
				Subject:  w.Subject,
				Message:  w.Message,
				Fix:      w.Fix,
			}
		}
	}
	return out
}

func fromProtoDiscardRequest(pb *zepb.SessionRequest, username string) *api.ConfigDiscardRequest {
	return &api.ConfigDiscardRequest{
		Username:  username,
		SessionID: pb.GetSessionId(),
	}
}

func execResultToProto(r *api.ExecResult) *zepb.CommandResponse {
	if r == nil {
		return &zepb.CommandResponse{Status: api.StatusError, Error: "nil result"}
	}
	resp := &zepb.CommandResponse{
		Status:   r.Status,
		Error:    r.Error,
		Warnings: r.Warnings,
	}
	if r.Data != nil {
		data, err := json.Marshal(r.Data)
		if err == nil {
			resp.Data = data
		}
	}
	return resp
}

func commandMetaToProto(cmd api.CommandMeta) *zepb.CommandInfo {
	info := &zepb.CommandInfo{
		Name:        cmd.Name,
		ShortHelp:   cmd.ShortHelp,
		Description: cmd.Description,
		ReadOnly:    cmd.ReadOnly,
	}
	if len(cmd.Params) > 0 {
		info.Params = make([]*zepb.ParamInfo, len(cmd.Params))
		for i, p := range cmd.Params {
			info.Params[i] = &zepb.ParamInfo{
				Name:        p.Name,
				Type:        p.Type,
				ShortHelp:   p.ShortHelp,
				Description: p.Description,
				Required:    p.Required,
			}
		}
	}
	return info
}
