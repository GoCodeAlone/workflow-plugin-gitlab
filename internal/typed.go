package internal

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/GoCodeAlone/workflow-plugin-gitlab/internal/contracts"
	sdk "github.com/GoCodeAlone/workflow/plugin/external/sdk"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"
)

func typedTriggerPipeline(client GitLabClient) sdk.TypedStepHandler[*contracts.TriggerPipelineConfig, *contracts.TriggerPipelineInput, *contracts.PipelineOutput] {
	return func(ctx context.Context, req sdk.TypedStepRequest[*contracts.TriggerPipelineConfig, *contracts.TriggerPipelineInput]) (*sdk.TypedStepResult[*contracts.PipelineOutput], error) {
		if err := validateGitLabTypedToken(req.Config, req.Input); err != nil {
			return &sdk.TypedStepResult[*contracts.PipelineOutput]{Output: &contracts.PipelineOutput{Error: err.Error()}, StopPipeline: true}, nil
		}
		step, err := newTriggerPipelineStep("", mergeMessages(req.Config, req.Input), client)
		if err != nil {
			return &sdk.TypedStepResult[*contracts.PipelineOutput]{Output: &contracts.PipelineOutput{Error: err.Error()}, StopPipeline: true}, nil
		}
		result, err := step.Execute(ctx, req.TriggerData, req.StepOutputs, req.Current, req.Metadata, nil)
		if err != nil {
			return nil, err
		}
		output := pipelineOutputFromMap(result.Output)
		return &sdk.TypedStepResult[*contracts.PipelineOutput]{Output: output, StopPipeline: result.StopPipeline || output.GetError() != ""}, nil
	}
}

func typedPipelineStatus(client GitLabClient) sdk.TypedStepHandler[*contracts.PipelineStatusConfig, *contracts.PipelineStatusInput, *contracts.PipelineOutput] {
	return func(ctx context.Context, req sdk.TypedStepRequest[*contracts.PipelineStatusConfig, *contracts.PipelineStatusInput]) (*sdk.TypedStepResult[*contracts.PipelineOutput], error) {
		if err := validateGitLabTypedToken(req.Config, req.Input); err != nil {
			return &sdk.TypedStepResult[*contracts.PipelineOutput]{Output: &contracts.PipelineOutput{Error: err.Error()}, StopPipeline: true}, nil
		}
		step, err := newPipelineStatusStep("", mergeMessages(req.Config, req.Input), client)
		if err != nil {
			return &sdk.TypedStepResult[*contracts.PipelineOutput]{Output: &contracts.PipelineOutput{Error: err.Error()}, StopPipeline: true}, nil
		}
		result, err := step.Execute(ctx, req.TriggerData, req.StepOutputs, req.Current, req.Metadata, nil)
		if err != nil {
			return nil, err
		}
		output := pipelineOutputFromMap(result.Output)
		return &sdk.TypedStepResult[*contracts.PipelineOutput]{Output: output, StopPipeline: result.StopPipeline || output.GetError() != ""}, nil
	}
}

func typedCreateMergeRequest(client GitLabClient) sdk.TypedStepHandler[*contracts.CreateMergeRequestConfig, *contracts.CreateMergeRequestInput, *contracts.MergeRequestOutput] {
	return func(ctx context.Context, req sdk.TypedStepRequest[*contracts.CreateMergeRequestConfig, *contracts.CreateMergeRequestInput]) (*sdk.TypedStepResult[*contracts.MergeRequestOutput], error) {
		if err := validateGitLabTypedToken(req.Config, req.Input); err != nil {
			return &sdk.TypedStepResult[*contracts.MergeRequestOutput]{Output: &contracts.MergeRequestOutput{Error: err.Error()}, StopPipeline: true}, nil
		}
		step, err := newCreateMRStep("", mergeMessages(req.Config, req.Input), client)
		if err != nil {
			return &sdk.TypedStepResult[*contracts.MergeRequestOutput]{Output: &contracts.MergeRequestOutput{Error: err.Error()}, StopPipeline: true}, nil
		}
		result, err := step.Execute(ctx, req.TriggerData, req.StepOutputs, req.Current, req.Metadata, nil)
		if err != nil {
			return nil, err
		}
		output := mergeRequestOutputFromMap(result.Output)
		return &sdk.TypedStepResult[*contracts.MergeRequestOutput]{Output: output, StopPipeline: result.StopPipeline || output.GetError() != ""}, nil
	}
}

func typedMRComment(client GitLabClient) sdk.TypedStepHandler[*contracts.MRCommentConfig, *contracts.MRCommentInput, *contracts.MRCommentOutput] {
	return func(ctx context.Context, req sdk.TypedStepRequest[*contracts.MRCommentConfig, *contracts.MRCommentInput]) (*sdk.TypedStepResult[*contracts.MRCommentOutput], error) {
		if err := validateGitLabTypedToken(req.Config, req.Input); err != nil {
			return &sdk.TypedStepResult[*contracts.MRCommentOutput]{Output: &contracts.MRCommentOutput{Error: err.Error()}, StopPipeline: true}, nil
		}
		step, err := newMRCommentStep("", mergeMessages(req.Config, req.Input), client)
		if err != nil {
			return &sdk.TypedStepResult[*contracts.MRCommentOutput]{Output: &contracts.MRCommentOutput{Error: err.Error()}, StopPipeline: true}, nil
		}
		result, err := step.Execute(ctx, req.TriggerData, req.StepOutputs, req.Current, req.Metadata, nil)
		if err != nil {
			return nil, err
		}
		output := mrCommentOutputFromMap(result.Output)
		return &sdk.TypedStepResult[*contracts.MRCommentOutput]{Output: output, StopPipeline: result.StopPipeline || output.GetError() != ""}, nil
	}
}

func typedParseWebhook() sdk.TypedStepHandler[*contracts.ParseWebhookConfig, *contracts.ParseWebhookInput, *contracts.ParseWebhookOutput] {
	return func(ctx context.Context, req sdk.TypedStepRequest[*contracts.ParseWebhookConfig, *contracts.ParseWebhookInput]) (*sdk.TypedStepResult[*contracts.ParseWebhookOutput], error) {
		step, err := newParseWebhookStep("", protoMessageToMap(req.Config))
		if err != nil {
			return &sdk.TypedStepResult[*contracts.ParseWebhookOutput]{Output: &contracts.ParseWebhookOutput{Error: err.Error()}}, nil
		}
		triggerData := map[string]any{}
		if req.Input != nil {
			if req.Input.GetEventType() != "" {
				triggerData["event_type"] = req.Input.GetEventType()
			}
			if req.Input.GetBody() != nil {
				triggerData["body"] = req.Input.GetBody().AsMap()
			}
			for key, value := range req.Input.GetFields() {
				triggerData[key] = value.AsInterface()
			}
		}
		result, err := step.Execute(ctx, triggerData, req.StepOutputs, req.Current, req.Metadata, nil)
		if err != nil {
			return nil, err
		}
		return &sdk.TypedStepResult[*contracts.ParseWebhookOutput]{Output: parseWebhookOutputFromMap(result.Output), StopPipeline: result.StopPipeline}, nil
	}
}

func (m *gitlabClientModule) InvokeMethod(method string, args map[string]any) (map[string]any, error) {
	return m.InvokeMethodContext(context.Background(), method, args)
}

func (m *gitlabClientModule) InvokeMethodContext(ctx context.Context, method string, args map[string]any) (map[string]any, error) {
	client := m.NewHTTPClient()
	if raw, exists := args["url"]; exists {
		value, ok := raw.(string)
		if !ok {
			return nil, fmt.Errorf("gitlab module endpoint conflict")
		}
		if value != "" {
			base, err := canonicalGitLabBase(value)
			if err != nil || base != m.url {
				return nil, fmt.Errorf("gitlab module endpoint conflict")
			}
		}
	}
	token := strVal(args, "token")
	if raw, exists := args["token"]; exists {
		if _, ok := raw.(string); !ok {
			return nil, fmt.Errorf("gitlab module credential conflict")
		}
	}
	if token == "" {
		token = m.token
	}
	switch method {
	case "trigger_pipeline":
		variables := mapStringString(args["variables"])
		ref := strVal(args, "ref")
		if ref == "" {
			ref = "main"
		}
		pipeline, err := client.TriggerPipeline(ctx, strVal(args, "project"), ref, variables, token)
		if err != nil {
			return nil, err
		}
		return pipelineToMap(pipeline), nil
	case "pipeline_status":
		pipelineID, ok := toInt(args["pipeline_id"])
		if !ok || pipelineID <= 0 {
			return nil, fmt.Errorf("gitlab pipeline identity invalid")
		}
		pipeline, err := client.GetPipeline(ctx, strVal(args, "project"), pipelineID, token)
		if err != nil {
			return nil, err
		}
		return pipelineToMap(pipeline), nil
	case "create_merge_request":
		mr, err := client.CreateMergeRequest(ctx, strVal(args, "project"), MergeRequestOptions{
			SourceBranch: strVal(args, "source_branch"),
			TargetBranch: strVal(args, "target_branch"),
			Title:        strVal(args, "title"),
			Description:  strVal(args, "description"),
		}, token)
		if err != nil {
			return nil, err
		}
		return mergeRequestToMap(mr), nil
	case "mr_comment":
		mrIID, ok := toInt(args["mr_iid"])
		if !ok || mrIID <= 0 {
			return nil, fmt.Errorf("gitlab merge request identity invalid")
		}
		if err := client.CommentOnMR(ctx, strVal(args, "project"), mrIID, strVal(args, "body"), token); err != nil {
			return nil, err
		}
		return map[string]any{"commented": true, "project": strVal(args, "project"), "mr_iid": mrIID}, nil
	default:
		return nil, fmt.Errorf("unknown method: %s", method)
	}
}

func (m *gitlabClientModule) InvokeTypedMethod(method string, input *anypb.Any) (*anypb.Any, error) {
	switch method {
	case "trigger_pipeline":
		args, err := unpackTypedArgs(input, &contracts.TriggerPipelineInput{})
		if err != nil {
			return nil, err
		}
		out, err := m.InvokeMethod(method, mergeMessages(&contracts.TriggerPipelineConfig{Token: m.token}, args))
		if err != nil {
			return nil, err
		}
		result := pipelineOutputFromMap(out)
		if result.GetError() != "" {
			return nil, fmt.Errorf("%s", result.GetError())
		}
		return anypb.New(result)
	case "pipeline_status":
		args, err := unpackTypedArgs(input, &contracts.PipelineStatusInput{})
		if err != nil {
			return nil, err
		}
		out, err := m.InvokeMethod(method, mergeMessages(&contracts.PipelineStatusConfig{Token: m.token}, args))
		if err != nil {
			return nil, err
		}
		result := pipelineOutputFromMap(out)
		if result.GetError() != "" {
			return nil, fmt.Errorf("%s", result.GetError())
		}
		return anypb.New(result)
	case "create_merge_request":
		args, err := unpackTypedArgs(input, &contracts.CreateMergeRequestInput{})
		if err != nil {
			return nil, err
		}
		out, err := m.InvokeMethod(method, mergeMessages(&contracts.CreateMergeRequestConfig{Token: m.token}, args))
		if err != nil {
			return nil, err
		}
		result := mergeRequestOutputFromMap(out)
		if result.GetError() != "" {
			return nil, fmt.Errorf("%s", result.GetError())
		}
		return anypb.New(result)
	case "mr_comment":
		args, err := unpackTypedArgs(input, &contracts.MRCommentInput{})
		if err != nil {
			return nil, err
		}
		out, err := m.InvokeMethod(method, mergeMessages(&contracts.MRCommentConfig{Token: m.token}, args))
		if err != nil {
			return nil, err
		}
		result := mrCommentOutputFromMap(out)
		if result.GetError() != "" {
			return nil, fmt.Errorf("%s", result.GetError())
		}
		return anypb.New(result)
	default:
		return nil, fmt.Errorf("unknown method: %s", method)
	}
}

func unpackTypedArgs[T proto.Message](input *anypb.Any, target T) (T, error) {
	if input == nil {
		var zero T
		return zero, fmt.Errorf("typed input is required")
	}
	if input.MessageName() != target.ProtoReflect().Descriptor().FullName() {
		var zero T
		return zero, fmt.Errorf("typed input type mismatch: expected %s, got %s", target.ProtoReflect().Descriptor().FullName(), input.MessageName())
	}
	if err := input.UnmarshalTo(target); err != nil {
		var zero T
		return zero, err
	}
	return target, nil
}

func validateGitLabTypedToken(config, input proto.Message) error {
	a := strVal(protoMessageToMap(config), "token")
	b := strVal(protoMessageToMap(input), "token")
	if a == "" || b == "" {
		return nil
	}
	left, err := resolveGitLabToken(a)
	if err != nil {
		return err
	}
	right, err := resolveGitLabToken(b)
	if err != nil {
		return err
	}
	if left != right {
		return fmt.Errorf("gitlab configured credential conflict")
	}
	return nil
}

func mergeMessages(messages ...proto.Message) map[string]any {
	merged := map[string]any{}
	for _, msg := range messages {
		for key, value := range protoMessageToMap(msg) {
			if isZeroTypedValue(value) {
				continue
			}
			merged[key] = value
		}
	}
	return merged
}

func protoMessageToMap(msg proto.Message) map[string]any {
	if msg == nil {
		return nil
	}
	raw, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(msg)
	if err != nil {
		return nil
	}
	var values map[string]any
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil
	}
	return values
}

func isZeroTypedValue(value any) bool {
	switch v := value.(type) {
	case string:
		return v == ""
	case float64:
		return v == 0
	case bool:
		return !v
	case []any:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	default:
		return value == nil
	}
}

func pipelineToMap(pipeline *Pipeline) map[string]any {
	if pipeline == nil {
		return nil
	}
	return map[string]any{
		"pipeline_id": pipeline.ID,
		"status":      pipeline.Status,
		"ref":         pipeline.Ref,
		"sha":         pipeline.SHA,
		"web_url":     pipeline.WebURL,
		"created_at":  pipeline.CreatedAt,
	}
}

func mergeRequestToMap(mr *MergeRequest) map[string]any {
	if mr == nil {
		return nil
	}
	return map[string]any{
		"mr_id":         mr.ID,
		"mr_iid":        mr.IID,
		"title":         mr.Title,
		"state":         mr.State,
		"source_branch": mr.SourceBranch,
		"target_branch": mr.TargetBranch,
		"web_url":       mr.WebURL,
	}
}

func pipelineOutputFromMap(values map[string]any) *contracts.PipelineOutput {
	if message := strVal(values, "error"); message != "" {
		return &contracts.PipelineOutput{Error: message}
	}
	id, ok := typedGitLabID(values, "pipeline_id")
	if !ok {
		return &contracts.PipelineOutput{Error: "gitlab pipeline identity not representable in typed contract"}
	}
	return &contracts.PipelineOutput{
		PipelineId: id,
		Status:     strVal(values, "status"),
		Ref:        strVal(values, "ref"),
		Sha:        strVal(values, "sha"),
		WebUrl:     strVal(values, "web_url"),
		CreatedAt:  strVal(values, "created_at"),
		Error:      strVal(values, "error"),
	}
}

func mergeRequestOutputFromMap(values map[string]any) *contracts.MergeRequestOutput {
	if message := strVal(values, "error"); message != "" {
		return &contracts.MergeRequestOutput{Error: message}
	}
	id, ok := typedGitLabID(values, "mr_id")
	iid, iok := typedGitLabID(values, "mr_iid")
	if !ok || !iok {
		return &contracts.MergeRequestOutput{Error: "gitlab merge request identity not representable in typed contract"}
	}
	return &contracts.MergeRequestOutput{
		MrId:         id,
		MrIid:        iid,
		Title:        strVal(values, "title"),
		State:        strVal(values, "state"),
		SourceBranch: strVal(values, "source_branch"),
		TargetBranch: strVal(values, "target_branch"),
		WebUrl:       strVal(values, "web_url"),
		Error:        strVal(values, "error"),
	}
}

func mrCommentOutputFromMap(values map[string]any) *contracts.MRCommentOutput {
	if message := strVal(values, "error"); message != "" {
		return &contracts.MRCommentOutput{Error: message}
	}
	iid, ok := typedGitLabID(values, "mr_iid")
	if !ok {
		return &contracts.MRCommentOutput{Error: "gitlab merge request identity not representable in typed contract"}
	}
	return &contracts.MRCommentOutput{
		Commented: boolVal(values, "commented"),
		Project:   strVal(values, "project"),
		MrIid:     iid,
		Error:     strVal(values, "error"),
	}
}

func parseWebhookOutputFromMap(values map[string]any) *contracts.ParseWebhookOutput {
	output := &contracts.ParseWebhookOutput{
		Parsed:    boolVal(values, "parsed"),
		EventType: strVal(values, "event_type"),
		Error:     strVal(values, "error"),
	}
	if payload, ok := values["payload"].(map[string]any); ok {
		output.Payload, _ = structpb.NewStruct(payload)
	}
	return output
}

func typedGitLabID(values map[string]any, key string) (int32, bool) {
	n, ok := toInt(values[key])
	return int32(n), ok && n > 0 && int64(n) <= 2147483647
}

func boolVal(values map[string]any, key string) bool {
	if values == nil {
		return false
	}
	v, _ := values[key].(bool)
	return v
}

func strVal(values map[string]any, key string) string {
	if values == nil {
		return ""
	}
	if v, ok := values[key].(string); ok {
		return v
	}
	return ""
}

func toInt(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int32:
		return int(v), true
	case int64:
		return int(v), int64(int(v)) == v
	case float64:
		return int(v), float64(int(v)) == v
	case json.Number:
		n, err := v.Int64()
		return int(n), err == nil && int64(int(n)) == n
	default:
		return 0, false
	}
}

func mapStringString(value any) map[string]string {
	switch vars := value.(type) {
	case map[string]string:
		return vars
	case map[string]any:
		out := make(map[string]string, len(vars))
		for key, value := range vars {
			out[key] = fmt.Sprintf("%v", value)
		}
		return out
	default:
		return nil
	}
}
