package internal

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	gitlab "gitlab.com/gitlab-org/api/client-go/v2"
)

// GitLabClient is the interface for interacting with the GitLab REST API v4.
// It is defined as an interface so tests can inject a mock.
type GitLabClient interface {
	TriggerPipeline(ctx context.Context, projectID, ref string, variables map[string]string, token string) (*Pipeline, error)
	GetPipeline(ctx context.Context, projectID string, pipelineID int, token string) (*Pipeline, error)
	CreateMergeRequest(ctx context.Context, projectID string, opts MergeRequestOptions, token string) (*MergeRequest, error)
	CommentOnMR(ctx context.Context, projectID string, mrIID int, body, token string) error
}

// Pipeline represents a GitLab CI pipeline.
type Pipeline struct {
	ID        int    `json:"id"`
	Status    string `json:"status"`
	Ref       string `json:"ref"`
	SHA       string `json:"sha"`
	WebURL    string `json:"web_url"`
	CreatedAt string `json:"created_at"`
}

// MergeRequest represents a GitLab merge request.
type MergeRequest struct {
	ID           int    `json:"id"`
	IID          int    `json:"iid"`
	Title        string `json:"title"`
	State        string `json:"state"`
	SourceBranch string `json:"source_branch"`
	TargetBranch string `json:"target_branch"`
	WebURL       string `json:"web_url"`
}

// MergeRequestOptions holds parameters for creating a merge request.
type MergeRequestOptions struct {
	SourceBranch string
	TargetBranch string
	Title        string
	Description  string
}

// httpGitLabClient owns the HTTP boundary used by the official GitLab SDK.
// The historical private name is retained; no API URL is assembled here.
type httpGitLabClient struct {
	baseURL    string
	httpClient *http.Client
	configErr  error
	boundToken string
}

func newHTTPGitLabClient(baseURL string) GitLabClient {
	base, client, err := newOwnedGitLabHTTPClient(baseURL)
	return &httpGitLabClient{baseURL: base, httpClient: client, configErr: err}
}

func (c *httpGitLabClient) sdkClient(token string) (*gitlab.Client, error) {
	if c.configErr != nil {
		return nil, c.configErr
	}
	if c.boundToken != "" {
		if token != "" && token != c.boundToken {
			return nil, errors.New("gitlab module credential conflict")
		}
		token = c.boundToken
	}
	if token == "" || strings.TrimSpace(token) != token || strings.ContainsAny(token, "\r\n\x00") {
		return nil, errors.New("gitlab token is required or invalid")
	}
	client, err := gitlab.NewClient(token, gitlab.WithBaseURL(c.baseURL), gitlab.WithHTTPClient(c.httpClient), gitlab.WithoutRetries())
	if err != nil {
		return nil, errors.New("gitlab API client initialization failed")
	}
	return client, nil
}

// A project is a positive numeric ID or a canonical namespace/project path,
// not an already escaped URL or a relative path. The SDK owns URL encoding.
func validGitLabProject(project string) bool {
	if project == "" || len(project) > 1024 {
		return false
	}
	if !strings.Contains(project, "/") {
		for _, c := range project {
			if c < '0' || c > '9' {
				return false
			}
		}
		id, err := strconv.ParseInt(project, 10, 64)
		return err == nil && id > 0 && strconv.FormatInt(id, 10) == project
	}
	for _, segment := range strings.Split(project, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
		for i := 0; i < len(segment); i++ {
			c := segment[i]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
				return false
			}
		}
	}
	return true
}

func gitLabObservedID(id int64) bool {
	return id > 0 && int64(int(id)) == id
}

func pipelineFromSDK(p *gitlab.Pipeline) (*Pipeline, error) {
	if p == nil || !gitLabObservedID(p.ID) {
		return nil, errors.New("gitlab pipeline response identity unproved")
	}
	created := ""
	if p.CreatedAt != nil {
		created = p.CreatedAt.Format(time.RFC3339Nano)
	}
	return &Pipeline{ID: int(p.ID), Status: p.Status, Ref: p.Ref, SHA: p.SHA, WebURL: p.WebURL, CreatedAt: created}, nil
}

func (c *httpGitLabClient) TriggerPipeline(ctx context.Context, projectID, ref string, variables map[string]string, token string) (*Pipeline, error) {
	if !validGitLabProject(projectID) {
		return nil, errors.New("gitlab project identity invalid")
	}
	client, err := c.sdkClient(token)
	if err != nil {
		return nil, err
	}
	opts := &gitlab.CreatePipelineOptions{Ref: gitlab.Ptr(ref)}
	if len(variables) > 0 {
		var vars []*gitlab.PipelineVariableOptions
		for key, value := range variables {
			vars = append(vars, &gitlab.PipelineVariableOptions{Key: gitlab.Ptr(key), Value: gitlab.Ptr(value)})
		}
		opts.Variables = &vars
	}
	p, resp, err := client.Pipelines.CreatePipeline(projectID, opts, gitlab.WithContext(ctx))
	if err != nil || gitLabStatusCode(resp) != http.StatusCreated {
		return nil, gitLabSDKFailure(ctx, gitLabStatusCode(resp))
	}
	return pipelineFromSDK(p)
}

func (c *httpGitLabClient) GetPipeline(ctx context.Context, projectID string, pipelineID int, token string) (*Pipeline, error) {
	if !validGitLabProject(projectID) || pipelineID <= 0 {
		return nil, errors.New("gitlab project or pipeline identity invalid")
	}
	client, err := c.sdkClient(token)
	if err != nil {
		return nil, err
	}
	p, resp, err := client.Pipelines.GetPipeline(projectID, int64(pipelineID), gitlab.WithContext(ctx))
	if err != nil || gitLabStatusCode(resp) != http.StatusOK {
		return nil, gitLabSDKFailure(ctx, gitLabStatusCode(resp))
	}
	result, err := pipelineFromSDK(p)
	if err != nil {
		return nil, err
	}
	if result.ID != pipelineID {
		return nil, errors.New("gitlab pipeline response identity mismatch")
	}
	return result, nil
}

func (c *httpGitLabClient) CreateMergeRequest(ctx context.Context, projectID string, opts MergeRequestOptions, token string) (*MergeRequest, error) {
	if !validGitLabProject(projectID) {
		return nil, errors.New("gitlab project identity invalid")
	}
	client, err := c.sdkClient(token)
	if err != nil {
		return nil, err
	}
	p := &gitlab.CreateMergeRequestOptions{SourceBranch: gitlab.Ptr(opts.SourceBranch), TargetBranch: gitlab.Ptr(opts.TargetBranch), Title: gitlab.Ptr(opts.Title)}
	if opts.Description != "" {
		p.Description = gitlab.Ptr(opts.Description)
	}
	m, resp, err := client.MergeRequests.CreateMergeRequest(projectID, p, gitlab.WithContext(ctx))
	if err != nil || gitLabStatusCode(resp) != http.StatusCreated {
		return nil, gitLabSDKFailure(ctx, gitLabStatusCode(resp))
	}
	if m == nil || !gitLabObservedID(m.ID) || !gitLabObservedID(m.IID) {
		return nil, errors.New("gitlab merge request response identity unproved")
	}
	return &MergeRequest{ID: int(m.ID), IID: int(m.IID), Title: m.Title, State: m.State, SourceBranch: m.SourceBranch, TargetBranch: m.TargetBranch, WebURL: m.WebURL}, nil
}

func (c *httpGitLabClient) CommentOnMR(ctx context.Context, projectID string, mrIID int, body, token string) error {
	if !validGitLabProject(projectID) || mrIID <= 0 {
		return errors.New("gitlab project or merge request identity invalid")
	}
	client, err := c.sdkClient(token)
	if err != nil {
		return err
	}
	note, resp, err := client.Notes.CreateMergeRequestNote(projectID, int64(mrIID), &gitlab.CreateMergeRequestNoteOptions{Body: gitlab.Ptr(body)}, gitlab.WithContext(ctx))
	if err != nil || gitLabStatusCode(resp) != http.StatusCreated {
		return gitLabSDKFailure(ctx, gitLabStatusCode(resp))
	}
	if note == nil || note.ID <= 0 {
		return errors.New("gitlab note response identity unproved")
	}
	return nil
}
