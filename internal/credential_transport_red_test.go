package internal

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const gitLabTransportCanary = "synthetic-gitlab-credential-canary"

func TestGitLabCredentialPlaintextRefusedBeforeNetwork(t *testing.T) {
	var calls atomic.Int32
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":42,"status":"created"}`)
		} else {
			_, _ = io.WriteString(w, `[]`)
		}
	}))
	defer sink.Close()
	ctx := context.Background()
	pipeline := newHTTPGitLabClient(sink.URL)
	if _, err := pipeline.TriggerPipeline(ctx, "group/project", "main", nil, gitLabTransportCanary); err == nil {
		t.Error("plaintext ordinary API accepted")
	}
	api, err := newSDKGitLabSecretsEnvironmentAPI(gitLabTransportCanary, sink.URL)
	if err == nil {
		_, err = api.ListVariables(ctx, gitLabVariableOptions{Scope: gitLabSecretScopeProject, Project: "group/project"})
		if err == nil {
			t.Error("plaintext SDK API accepted")
		}
	}
	if calls.Load() != 0 {
		t.Error("unapproved plaintext endpoint received a request")
	}
	if err != nil && strings.Contains(err.Error(), gitLabTransportCanary) {
		t.Error("endpoint refusal disclosed synthetic credential")
	}
}
