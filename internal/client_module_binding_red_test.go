package internal

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	sdk "github.com/GoCodeAlone/workflow/plugin/external/sdk"
)

func TestGitLabNamedCredentialBinding(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("PRIVATE-TOKEN") != "fixture-module-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":42,"status":"created"}`)
	}))
	defer server.Close()
	provider := NewGitLabPlugin()
	_, err := provider.(sdk.ModuleProvider).CreateModule("gitlab.client", "fixture", map[string]any{"url": server.URL, "token": "fixture-module-token"})
	if err != nil {
		t.Fatal(err)
	}
	step, err := provider.(sdk.StepProvider).CreateStep("step.gitlab_trigger_pipeline", "trigger", map[string]any{"client": "fixture", "project": "group/project"})
	if err != nil {
		t.Fatal(err)
	}
	p, ok := step.(*triggerPipelineStep).client.(*httpGitLabClient)
	if !ok {
		t.Fatal("expected real provider client")
	}
	trustGitLabFixture(t, p.httpClient, server)
	result, err := step.Execute(context.Background(), nil, nil, nil, nil, nil)
	if err != nil || result == nil || result.StopPipeline || result.Output["pipeline_id"] != 42 || calls.Load() != 1 {
		t.Error("named module's credential did not reach the authorized endpoint")
	}
	for _, wrong := range []map[string]any{
		{"token": "other-fixture-token"},
		{"url": "https://other.example.invalid"},
	} {
		wrong["client"] = "fixture"
		wrong["project"] = "group/project"
		if _, err := provider.(sdk.StepProvider).CreateStep("step.gitlab_trigger_pipeline", "trigger", wrong); err == nil {
			t.Error("conflicting module credential/origin accepted")
		}
	}
	if calls.Load() != 1 {
		t.Error("module conflict reached transport")
	}
}

func TestGitLabProductionTokenIsNotMock(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("PRIVATE-TOKEN") != "mock" {
			t.Error("fixture token changed")
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	step, err := newTriggerPipelineStep("trigger", map[string]any{"project": "group/project", "url": server.URL, "token": "mock"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := step.client.(*httpGitLabClient); ok {
		trustGitLabFixture(t, p.httpClient, server)
	}
	result, err := step.Execute(context.Background(), nil, nil, nil, nil, nil)
	if err != nil || result == nil || !result.StopPipeline || calls.Load() != 1 {
		t.Error("a configuration sentinel fabricated mutation success")
	}
}
