package internal

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/GoCodeAlone/workflow-plugin-gitlab/internal/contracts"
	sdk "github.com/GoCodeAlone/workflow/plugin/external/sdk"
	"google.golang.org/protobuf/types/known/anypb"
)

func gitLabSDKFixture(t *testing.T, token string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	calls := new(atomic.Int32)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.TLS == nil || r.Header.Get("PRIVATE-TOKEN") != token {
			t.Error("SDK credential mismatch")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		p := r.URL.EscapedPath()
		if !strings.HasPrefix(p, "/gitlab/api/v4/projects/") {
			t.Error("SDK wrong API prefix")
			http.NotFound(w, r)
			return
		}
		// Exact SDK encoding retains nested namespaces and escapes literal dots.
		p = strings.TrimPrefix(p, "/gitlab/api/v4/projects/")
		var project string
		for _, candidate := range []string{"group%2Fproject", "group%2Ename%2Fsub%2Fproject"} {
			if strings.HasPrefix(p, candidate+"/") {
				project = candidate
				break
			}
		}
		if project == "" {
			t.Error("SDK project identity encoding changed")
			http.NotFound(w, r)
			return
		}
		switch strings.TrimPrefix(p, project) {
		case "/pipeline":
			var body map[string]any
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil || body["ref"] != "main" {
				t.Error("pipeline request changed")
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":42,"status":"created","ref":"main","created_at":"2026-12-01T02:03:04Z"}`)
		case "/pipelines/77":
			if r.Method != http.MethodGet {
				t.Error("status method changed")
			}
			_, _ = io.WriteString(w, `{"id":77,"status":"success","ref":"main"}`)
		case "/merge_requests":
			var body map[string]any
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil || body["source_branch"] != "feature" || body["target_branch"] != "main" || body["title"] != "Fixture" {
				t.Error("MR request changed")
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":100,"iid":2,"title":"Fixture","state":"opened","source_branch":"feature","target_branch":"main"}`)
		case "/merge_requests/2/notes":
			var body map[string]any
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil || body["body"] != "Fixture note" {
				t.Error("note request changed")
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":101}`)
		default:
			t.Error("unexpected SDK path")
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server, calls
}

func TestGitLabSDKOrdinaryOperationAndIdentity(t *testing.T) {
	server, calls := gitLabSDKFixture(t, "fixture-direct-token")
	p := newHTTPGitLabClient(server.URL + "/gitlab").(*httpGitLabClient)
	trustGitLabFixture(t, p.httpClient, server)
	ctx := context.Background()
	project := "group.name/sub/project"
	pipeline, err := p.TriggerPipeline(ctx, project, "main", nil, "fixture-direct-token")
	if err != nil || pipeline == nil || pipeline.ID != 42 || pipeline.CreatedAt != "2026-12-01T02:03:04Z" {
		t.Fatal("SDK pipeline failed")
	}
	status, err := p.GetPipeline(ctx, project, 77, "fixture-direct-token")
	if err != nil || status == nil || status.ID != 77 || status.Status != "success" {
		t.Fatal("SDK status failed")
	}
	mr, err := p.CreateMergeRequest(ctx, project, MergeRequestOptions{SourceBranch: "feature", TargetBranch: "main", Title: "Fixture"}, "fixture-direct-token")
	if err != nil || mr == nil || mr.ID != 100 || mr.IID != 2 {
		t.Fatal("SDK MR failed")
	}
	if err := p.CommentOnMR(ctx, project, 2, "Fixture note", "fixture-direct-token"); err != nil {
		t.Fatal("SDK note failed")
	}
	for _, bad := range []string{"group/../project", "group/%2e%2e/project", "group/project?x=1", "group/project#fragment", "group\\project", "group//project", "https://other.invalid/repo", "0"} {
		if _, err := p.TriggerPipeline(ctx, bad, "main", nil, "fixture-direct-token"); err == nil {
			t.Error("invalid project accepted")
		}
	}
	if calls.Load() != 4 {
		t.Error("invalid identity reached network or operation retried")
	}
	req, err := http.NewRequest(http.MethodGet, server.URL+"/other/api/v4/projects/1", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("PRIVATE-TOKEN", "fixture-direct-token")
	if _, err = p.httpClient.Do(req); err == nil {
		t.Error("request escaped configured API prefix")
	}
	if calls.Load() != 4 {
		t.Error("prefix refusal reached network")
	}
}

func TestGitLabSDKTypedModuleConflictAndService(t *testing.T) {
	server, calls := gitLabSDKFixture(t, "fixture-module-token")
	provider := NewGitLabPlugin().(*gitlabPlugin)
	module, err := provider.CreateModule("gitlab.client", "fixture", map[string]any{"url": server.URL + "/gitlab", "token": "fixture-module-token"})
	if err != nil {
		t.Fatal(err)
	}
	m := module.(*gitlabClientModule)
	trustGitLabFixture(t, m.NewHTTPClient().(*httpGitLabClient).httpClient, server)
	cfg := &contracts.TriggerPipelineConfig{Client: "fixture", Project: "group/project", Ref: "main"}
	packed, err := anypb.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.CreateTypedStep("step.gitlab_trigger_pipeline", "trigger", packed); err != nil {
		t.Fatal(err)
	}
	client, err := provider.clientFromTypedConfig(packed)
	if err != nil {
		t.Fatal(err)
	}
	result, err := typedTriggerPipeline(client)(context.Background(), sdk.TypedStepRequest[*contracts.TriggerPipelineConfig, *contracts.TriggerPipelineInput]{Config: cfg, Input: &contracts.TriggerPipelineInput{}})
	if err != nil || result.StopPipeline || result.Output.GetPipelineId() != 42 {
		t.Fatal("typed module operation failed")
	}
	result, err = typedTriggerPipeline(client)(context.Background(), sdk.TypedStepRequest[*contracts.TriggerPipelineConfig, *contracts.TriggerPipelineInput]{Config: cfg, Input: &contracts.TriggerPipelineInput{Token: "other-fixture-token"}})
	if err != nil || !result.StopPipeline || result.Output.GetError() == "" {
		t.Error("typed caller changed module account")
	}
	in, err := anypb.New(&contracts.PipelineStatusInput{Project: "group/project", PipelineId: 77})
	if err != nil {
		t.Fatal(err)
	}
	out, err := m.InvokeTypedMethod("pipeline_status", in)
	var pipeline contracts.PipelineOutput
	if err != nil || out.UnmarshalTo(&pipeline) != nil || pipeline.GetPipelineId() != 77 {
		t.Fatal("typed service failed")
	}
	if _, err := m.InvokeMethod("pipeline_status", map[string]any{"project": "group/project", "pipeline_id": 77, "token": "other-fixture-token"}); err == nil {
		t.Error("service caller changed module account")
	}
	if _, err := m.InvokeMethod("pipeline_status", map[string]any{"project": "group/project", "pipeline_id": 77, "url": "https://other.invalid"}); err == nil {
		t.Error("service caller changed module origin")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.InvokeMethodContext(ctx, "pipeline_status", map[string]any{"project": "group/project", "pipeline_id": 77}); err == nil {
		t.Error("canceled service succeeded")
	}
	if calls.Load() != 2 {
		t.Error("credential conflict or cancel reached network")
	}
}

func TestGitLabSDKTypedIdentityOverflowAndMalformedReply(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":2147483648,"status":"created"}`)
		} else {
			_, _ = io.WriteString(w, `{"id":78,"status":"success"}`)
		}
	}))
	defer server.Close()
	client := newHTTPGitLabClient(server.URL).(*httpGitLabClient)
	trustGitLabFixture(t, client.httpClient, server)
	ctx := context.Background()
	result, err := typedTriggerPipeline(client)(ctx, sdk.TypedStepRequest[*contracts.TriggerPipelineConfig, *contracts.TriggerPipelineInput]{
		Config: &contracts.TriggerPipelineConfig{Project: "group/project", Token: "fixture-token"}, Input: &contracts.TriggerPipelineInput{},
	})
	if err != nil || result == nil || !result.StopPipeline || result.Output.GetError() == "" || result.Output.GetPipelineId() != 0 {
		t.Error("unrepresentable typed identity falsely succeeded")
	}
	if _, err := client.GetPipeline(ctx, "group/project", 77, "fixture-token"); err == nil {
		t.Error("mismatched observed pipeline accepted")
	}
}

func TestGitLabSDKTransportRefusesForeignHTTPSAndPort(t *testing.T) {
	var originCalls, sinkCalls atomic.Int32
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		originCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer origin.Close()
	sink := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sinkCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer sink.Close()
	client := newHTTPGitLabClient(origin.URL).(*httpGitLabClient)
	trustGitLabFixture(t, client.httpClient, origin)
	// Both URLs point only at loopback fixture infrastructure. The first
	// changes the configured port, the second its hostname at the same port.
	parsed, err := url.Parse(origin.URL)
	if err != nil {
		t.Fatal(err)
	}
	alternate := &url.URL{Scheme: "https", Host: net.JoinHostPort("localhost", parsed.Port())}
	for _, target := range []string{sink.URL, alternate.String()} {
		req, err := http.NewRequest(http.MethodGet, target+"/api/v4/projects/1", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("PRIVATE-TOKEN", "fixture-token")
		if _, err := client.httpClient.Do(req); err == nil || !strings.Contains(err.Error(), "gitlab request origin refused") {
			t.Error("foreign origin not refused by owner boundary")
		}
	}
	if originCalls.Load() != 0 || sinkCalls.Load() != 0 {
		t.Error("foreign origin reached a local fixture")
	}
}

func TestGitLabSDKExplicitHTTPFailuresDoNotRetry(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusInternalServerError} {
		for _, method := range []string{"POST", "GET"} {
			t.Run(method+"/"+http.StatusText(status), func(t *testing.T) {
				var calls atomic.Int32
				server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					if r.Method != method {
						t.Error("unexpected method")
					}
					w.Header().Set("Retry-After", "0")
					w.WriteHeader(status)
					_, _ = io.WriteString(w, `{"message":"synthetic-gitlab-credential-canary"}`)
				}))
				defer server.Close()
				p := newHTTPGitLabClient(server.URL).(*httpGitLabClient)
				trustGitLabFixture(t, p.httpClient, server)
				var err error
				if method == "POST" {
					_, err = p.TriggerPipeline(context.Background(), "group/project", "main", nil, "fixture-token")
				} else {
					_, err = p.GetPipeline(context.Background(), "group/project", 77, "fixture-token")
				}
				if err == nil || strings.Contains(err.Error(), gitLabTransportCanary) || calls.Load() != 1 {
					t.Error("explicit provider refusal retried or exposed raw content")
				}
			})
		}
	}
}

func TestGitLabWrongTypeEndpointNeverDefaults(t *testing.T) {
	raw := map[string]any{"url": true, "token": "fixture-token", "project": "group/project", "ref": "main", "pipeline_id": 77, "source_branch": "main", "title": "Fixture", "mr_iid": 2, "body": "Fixture", "scope": "project", "key": "EXAMPLE", "value": "fixture", "name": "fixture"}
	provider := NewGitLabPlugin().(*gitlabPlugin)
	if _, err := provider.CreateModule("gitlab.client", "fixture", raw); err == nil {
		t.Error("wrong-type module origin silently defaulted")
	}
	for _, kind := range []string{"step.gitlab_trigger_pipeline", "step.gitlab_pipeline_status", "step.gitlab_create_merge_request", "step.gitlab_mr_comment", "step.gitlab_secret_set", "step.gitlab_secret_list", "step.gitlab_environment_ensure", "step.gitlab_environment_list"} {
		if _, err := provider.CreateStep(kind, "fixture", raw); err == nil {
			t.Error("wrong-type step origin silently defaulted")
		}
	}
	if _, err := provider.CreateStep("step.gitlab_trigger_pipeline", "fixture", map[string]any{"client": true, "token": "fixture-token", "project": "group/project"}); err == nil {
		t.Error("wrong-type named module selector silently defaulted")
	}
}
