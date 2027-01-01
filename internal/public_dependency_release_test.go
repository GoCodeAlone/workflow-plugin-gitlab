package internal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublicDependencyReleaseCredentials(t *testing.T) {
	cases := []struct {
		file     string
		required []string
		tokens   int
		dispatch int
	}{
		{
			file: ".github/workflows/ci.yml",
			required: []string{
				"persist-credentials: false",
				"go mod verify",
				"go mod tidy -diff",
				"go vet -mod=readonly ./...",
				"go test -mod=readonly -race -count=1 -v ./...",
			},
		},
		{
			file: ".github/workflows/release.yml",
			required: []string{
				"fetch-depth: 0\n          persist-credentials: false",
				"GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}\n          WFCTL_VERSION: v0.79.0",
				"if [ \"${actual_sha}\" != \"${expected_sha}\" ]; then",
				"plugin validate-contract --for-publish",
				"args: release --clean\n        env:\n          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}",
				"plugin verify-capabilities --binary",
				"GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}\n        run: gh release edit",
				"token: ${{ secrets.repo_dispatch_token }}",
			},
			tokens:   3,
			dispatch: 1,
		},
		{
			file: ".goreleaser.yaml",
			required: []string{
				"go mod tidy",
				"CGO_ENABLED=0",
				"main: ./cmd/workflow-plugin-gitlab",
				"draft: true",
				"plugin.json",
				"plugin.contracts.json",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(tc.file)))
			if err != nil {
				t.Fatal(err)
			}
			source := strings.ReplaceAll(string(raw), "\r\n", "\n")
			for _, forbidden := range []string{"GOPRIVATE", "GONOPROXY", "GONOSUMDB", "GONOSUMCHECK", "GOINSECURE", "insteadOf", "git config --global"} {
				if strings.Contains(source, forbidden) {
					t.Errorf("public module workflow contains forbidden credential or checksum bypass %q", forbidden)
				}
			}
			if strings.Count(source, "${{ secrets.GITHUB_TOKEN }}") != tc.tokens ||
				strings.Count(source, "${{ secrets.repo_dispatch_token }}") != tc.dispatch {
				t.Error("release credentials are not limited to their existing scoped operations")
			}
			for _, required := range tc.required {
				if !strings.Contains(source, required) {
					t.Errorf("existing validation or scoped release authority missing: %q", required)
				}
			}
		})
	}
}
