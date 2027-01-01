package internal

import (
	"context"
	"errors"
	"os"
	"strings"
)

// Resolve only a complete environment reference; a literal credential that
// contains '$' is never rewritten. The host may already have resolved secrets.
func resolveGitLabToken(value string) (string, error) {
	name := ""
	if strings.HasPrefix(value, "${") && strings.HasSuffix(value, "}") {
		name = value[2 : len(value)-1]
	} else if strings.HasPrefix(value, "$") {
		name = value[1:]
		for i, c := range name {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || i > 0 && c >= '0' && c <= '9') {
				name = ""
				break
			}
		}
	}
	if name != "" {
		for i, c := range name {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || i > 0 && c >= '0' && c <= '9') {
				return "", errors.New("gitlab token reference invalid")
			}
		}
		var ok bool
		value, ok = os.LookupEnv(name)
		if !ok || value == "" {
			return "", errors.New("gitlab token reference unresolved")
		}
	} else if strings.HasPrefix(value, "${") {
		return "", errors.New("gitlab token reference invalid")
	}
	return value, nil
}

// gitlabClientModule owns the selected origin and credential for named steps
// and service methods. The per-module HTTP transport is reused, not recreated.
type gitlabClientModule struct {
	name   string
	url    string
	token  string
	client *httpGitLabClient
}

func newClientModule(name string, config map[string]any) (*gitlabClientModule, error) {
	rawURL, ok := config["url"].(string)
	if _, exists := config["url"]; exists && !ok {
		return nil, errors.New("gitlab HTTPS endpoint invalid")
	}
	rawToken, ok := config["token"].(string)
	if _, exists := config["token"]; exists && !ok {
		return nil, errors.New("gitlab token is required or invalid")
	}
	token, err := resolveGitLabToken(rawToken)
	if err != nil {
		return nil, err
	}
	if token == "" || strings.TrimSpace(token) != token || strings.ContainsAny(token, "\r\n\x00") {
		return nil, errors.New("gitlab token is required or invalid")
	}
	client := newHTTPGitLabClient(rawURL).(*httpGitLabClient)
	if client.configErr != nil {
		return nil, client.configErr
	}
	client.boundToken = token
	return &gitlabClientModule{name: name, url: client.baseURL, token: token, client: client}, nil
}

func (m *gitlabClientModule) Init() error                   { return nil }
func (m *gitlabClientModule) Start(_ context.Context) error { return nil }
func (m *gitlabClientModule) Stop(_ context.Context) error {
	m.client.httpClient.CloseIdleConnections()
	return nil
}

func (m *gitlabClientModule) NewHTTPClient() GitLabClient { return m.client }
