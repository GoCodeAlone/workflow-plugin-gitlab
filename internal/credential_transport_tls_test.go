package internal

import (
	"compress/gzip"
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Tests only: installs the owned fixture certificate in the existing
// origin-checking transport. No production option can select this transport.
func trustGitLabFixture(t *testing.T, c *http.Client, server *httptest.Server) {
	t.Helper()
	guard, ok := c.Transport.(*ownedGitLabTransport)
	if !ok {
		t.Fatal("missing owned GitLab request boundary")
	}
	transport := server.Client().Transport.(*http.Transport).Clone()
	transport.Proxy = nil
	guard.next = transport
	t.Cleanup(c.CloseIdleConnections)
}

func TestGitLabOwnedEndpointPolicy(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"", "https://gitlab.com"},
		{"https://git.example.invalid", "https://git.example.invalid"},
		{"https://git.example.invalid:8443/gitlab/", "https://git.example.invalid:8443/gitlab"},
		{"https://git.example.invalid/gitlab/api/v4/", "https://git.example.invalid/gitlab"},
		{"http://git.example.invalid", ""},
		{"https://user:" + gitLabTransportCanary + "@git.example.invalid", ""},
		{"https://git.example.invalid/?token=" + gitLabTransportCanary, ""},
		{"https://git.example.invalid/#" + gitLabTransportCanary, ""},
		{"https://git.example.invalid/?", ""},
		{"https://git.example.invalid/#", ""},
		{"https://git.example.invalid/a/../b", ""},
		{"https://git.example.invalid/%2f", ""},
		{"https://git.example.invalid/a//b", ""},
		{"https://", ""},
		{"file:///tmp/test", ""},
	} {
		base, client, err := newOwnedGitLabHTTPClient(tc.raw)
		if tc.want == "" {
			if err == nil || client != nil || strings.Contains(err.Error(), gitLabTransportCanary) {
				t.Error("unsafe endpoint accepted or leaked")
			}
			continue
		}
		if err != nil || base != tc.want || client == nil {
			t.Fatal("valid configured HTTPS endpoint refused")
		}
		guard, ok := client.Transport.(*ownedGitLabTransport)
		if !ok {
			t.Fatal("owned origin boundary missing")
		}
		transport, ok := guard.next.(*http.Transport)
		if !ok || transport.Proxy != nil || transport.TLSClientConfig == nil ||
			transport.TLSClientConfig.InsecureSkipVerify || transport.TLSClientConfig.MinVersion < tls.VersionTLS12 ||
			client.Timeout != 30*time.Second || client.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
			t.Error("production transport policy changed")
		}
		client.CloseIdleConnections()
	}
}

func TestGitLabOwnedRealCredentialRequests(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.TLS == nil || r.Header.Get("PRIVATE-TOKEN") != gitLabTransportCanary {
			t.Error("actual credential request was not authenticated TLS")
		}
		switch r.URL.EscapedPath() {
		case "/gitlab/api/v4/projects/group%2Fproject/pipeline":
			var req struct {
				Ref       string
				Variables []map[string]string
			}
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&req) != nil ||
				req.Ref != "main" || len(req.Variables) != 1 || req.Variables[0]["value"] != "fixture-value" {
				t.Error("ordinary request changed")
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":42,"status":"created","ref":"main"}`)
		case "/gitlab/api/v4/projects/group%2Fproject/variables/NEW_VARIABLE":
			if r.Method != http.MethodGet {
				t.Error("actual SDK lookup method changed")
			}
			http.NotFound(w, r)
		case "/gitlab/api/v4/projects/group%2Fproject/variables":
			if r.Method == http.MethodPost {
				var req map[string]any
				if json.NewDecoder(r.Body).Decode(&req) != nil || req["key"] != "NEW_VARIABLE" || req["value"] != "synthetic-secret" {
					t.Error("actual SDK create body changed")
				}
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, `{"key":"NEW_VARIABLE","value":"synthetic-secret","environment_scope":"*","masked":true}`)
			} else {
				if r.Method != http.MethodGet || r.URL.Query().Get("per_page") != "100" {
					t.Error("actual SDK list request changed")
				}
				_, _ = io.WriteString(w, `[{"key":"EXAMPLE","value":"synthetic-secret","environment_scope":"*","masked":true}]`)
			}
		default:
			t.Error("unexpected fixture request path")
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	ctx := context.Background()
	p := newHTTPGitLabClient(server.URL + "/gitlab").(*httpGitLabClient)
	trustGitLabFixture(t, p.httpClient, server)
	got, err := p.TriggerPipeline(ctx, "group/project", "main", map[string]string{"FIXTURE": "fixture-value"}, gitLabTransportCanary)
	if err != nil || got == nil || got.ID != 42 || got.Ref != "main" {
		t.Fatal("ordinary HTTPS operation failed")
	}
	raw, err := newSDKGitLabSecretsEnvironmentAPI(gitLabTransportCanary, server.URL+"/gitlab")
	if err != nil {
		t.Fatal(err)
	}
	api := raw.(*sdkGitLabSecretsEnvironmentAPI)
	trustGitLabFixture(t, api.client.HTTPClient(), server)
	vars, err := api.ListVariables(ctx, gitLabVariableOptions{Scope: gitLabSecretScopeProject, Project: "group/project"})
	if err != nil || len(vars) != 1 || vars[0].Key != "EXAMPLE" || !vars[0].Masked {
		t.Fatal("actual SDK HTTPS operation failed")
	}
	created, err := api.SetVariable(ctx, gitLabVariableOptions{Scope: gitLabSecretScopeProject, Project: "group/project", Key: "NEW_VARIABLE", Value: "synthetic-secret", EnvironmentScope: "*", Masked: true})
	if err != nil || created.Key != "NEW_VARIABLE" || !created.Masked {
		t.Fatal("actual SDK HTTPS create failed")
	}
	b, _ := json.Marshal([]any{vars, created})
	if strings.Contains(string(b), "synthetic-secret") || calls.Load() != 4 {
		t.Error("SDK secret output escaped or request repeated")
	}
}

func TestGitLabOwnedRedirectAndErrorRefusal(t *testing.T) {
	for _, name := range []string{"external_redirect", "same_origin_redirect", "provider_error", "gzip_limit", "chunked_limit"} {
		t.Run(name, func(t *testing.T) {
			var sinkCalls, originCalls atomic.Int32
			sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sinkCalls.Add(1)
				w.WriteHeader(http.StatusCreated)
			}))
			defer sink.Close()
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				originCalls.Add(1)
				if r.URL.Path == "/redirect-target" {
					t.Error("same-origin redirect followed")
					w.WriteHeader(http.StatusOK)
					return
				}
				switch name {
				case "external_redirect":
					w.Header().Set("Location", sink.URL+"/redirect-target")
					w.WriteHeader(http.StatusTemporaryRedirect)
				case "same_origin_redirect":
					w.Header().Set("Location", "/redirect-target")
					w.WriteHeader(http.StatusTemporaryRedirect)
				case "provider_error":
					w.WriteHeader(http.StatusBadRequest)
					_, _ = io.WriteString(w, `{"message":"`+gitLabTransportCanary+`"}`)
				case "gzip_limit", "chunked_limit":
					var out io.Writer = w
					if name == "gzip_limit" {
						w.Header().Set("Content-Encoding", "gzip")
						gz := gzip.NewWriter(w)
						defer gz.Close()
						out = gz
					}
					w.WriteHeader(http.StatusCreated)
					block := strings.Repeat("a", 64<<10)
					for i := int64(0); i < gitLabBodyLimit/int64(len(block))+1; i++ {
						if _, err := io.WriteString(out, block); err != nil {
							return
						}
					}
				}
			}))
			defer server.Close()
			ctx := context.Background()
			p := newHTTPGitLabClient(server.URL).(*httpGitLabClient)
			trustGitLabFixture(t, p.httpClient, server)
			_, e := p.TriggerPipeline(ctx, "group/project", "main", nil, gitLabTransportCanary)
			if e == nil || strings.Contains(e.Error(), gitLabTransportCanary) {
				t.Error("ordinary request accepted refusal or exposed raw detail")
			}
			raw, e := newSDKGitLabSecretsEnvironmentAPI(gitLabTransportCanary, server.URL)
			if e != nil {
				t.Fatal(e)
			}
			api := raw.(*sdkGitLabSecretsEnvironmentAPI)
			trustGitLabFixture(t, api.client.HTTPClient(), server)
			_, e = api.ListVariables(ctx, gitLabVariableOptions{Scope: gitLabSecretScopeProject, Project: "group/project"})
			if e == nil || strings.Contains(e.Error(), gitLabTransportCanary) {
				t.Error("SDK request accepted refusal or exposed raw detail")
			}
			if originCalls.Load() != 2 || sinkCalls.Load() != 0 {
				t.Error("redirect or retry escaped exact owned requests")
			}
		})
	}
}

func TestGitLabOwnedRequestPreflightAndTLSRefusal(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":42}`)
	}))
	defer server.Close()
	p := newHTTPGitLabClient(server.URL).(*httpGitLabClient)
	if _, err := p.TriggerPipeline(context.Background(), "group/project", "main", nil, gitLabTransportCanary); err == nil {
		t.Error("untrusted TLS certificate accepted")
	}
	trustGitLabFixture(t, p.httpClient, server)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.TriggerPipeline(ctx, "group/project", "main", nil, gitLabTransportCanary); err == nil {
		t.Error("canceled request succeeded")
	}
	if _, err := p.TriggerPipeline(context.Background(), "group/project", "main", map[string]string{"TOKEN": strings.Repeat("a", int(gitLabBodyLimit)+1)}, gitLabTransportCanary); err == nil {
		t.Error("oversized request succeeded")
	}
	req, err := http.NewRequest(http.MethodGet, server.URL+"/api/v4/projects/1", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "different.invalid"
	req.Header.Set("PRIVATE-TOKEN", gitLabTransportCanary)
	if _, err = p.httpClient.Do(req); err == nil {
		t.Error("request Host override succeeded")
	}
	if calls.Load() != 0 {
		t.Error("untrusted, canceled or oversized request reached server")
	}
}
