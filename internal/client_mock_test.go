package internal

import (
	"context"
	"fmt"
	"time"
)

// mockGitLabClient is explicitly injected by unit tests only.
type mockGitLabClient struct{}

func (m *mockGitLabClient) TriggerPipeline(_ context.Context, projectID, ref string, _ map[string]string, _ string) (*Pipeline, error) {
	return &Pipeline{
		ID:        42,
		Status:    "created",
		Ref:       ref,
		SHA:       "abc123def456",
		WebURL:    "https://gitlab.example.com/" + projectID + "/-/pipelines/42",
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (m *mockGitLabClient) GetPipeline(_ context.Context, projectID string, pipelineID int, _ string) (*Pipeline, error) {
	return &Pipeline{
		ID:     pipelineID,
		Status: "success",
		Ref:    "main",
		SHA:    "abc123def456",
		WebURL: fmt.Sprintf("https://gitlab.example.com/%s/-/pipelines/%d", projectID, pipelineID),
	}, nil
}

func (m *mockGitLabClient) CreateMergeRequest(_ context.Context, projectID string, opts MergeRequestOptions, _ string) (*MergeRequest, error) {
	return &MergeRequest{
		ID:           100,
		IID:          1,
		Title:        opts.Title,
		State:        "opened",
		SourceBranch: opts.SourceBranch,
		TargetBranch: opts.TargetBranch,
		WebURL:       "https://gitlab.example.com/" + projectID + "/-/merge_requests/1",
	}, nil
}

func (m *mockGitLabClient) CommentOnMR(_ context.Context, _ string, _ int, _, _ string) error {
	return nil
}
