package internal

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const gitLabBodyLimit int64 = 8 << 20

// canonicalGitLabBase accepts an explicit self-managed HTTPS instance, including
// a simple relative install prefix. The optional canonical API suffix is
// normalized once so both existing callers and the SDK use the same root.
func canonicalGitLabBase(raw string) (string, error) {
	if raw == "" {
		raw = "https://gitlab.com"
	}
	invalid := errors.New("gitlab HTTPS endpoint invalid")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") ||
		u.RawPath != "" || strings.Contains(raw, "%") {
		return "", invalid
	}
	prefix := strings.TrimSuffix(u.Path, "/")
	if prefix != "" {
		if !strings.HasPrefix(prefix, "/") {
			return "", invalid
		}
		for _, segment := range strings.Split(prefix[1:], "/") {
			if segment == "" || segment == "." || segment == ".." {
				return "", invalid
			}
			for i := 0; i < len(segment); i++ {
				c := segment[i]
				if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' ||
					c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == '~') {
					return "", invalid
				}
			}
		}
	}
	u.Path = strings.TrimSuffix(prefix, "/api/v4")
	return u.String(), nil
}

// ownedGitLabTransport guards the actual request and response boundary shared
// by the handwritten adapter and the official SDK. The configured HTTPS
// origin, not a redirect or a request's Host override, owns the credential.
// The complete bounded success body is read before the SDK can decode it;
// non-success bodies are never passed to the SDK's raw error decoder.
type ownedGitLabTransport struct {
	host      string
	apiPrefix string
	next      http.RoundTripper
}

// Check the actual configured API prefix before credential-bearing transport.
// Encoded namespace slashes remain valid SDK project identifiers; decoded
// traversal segments, alternate path delimiters and control bytes do not.
func validGitLabAPIPath(u *url.URL, prefix string) bool {
	if !strings.HasPrefix(u.EscapedPath(), prefix) || !strings.HasPrefix(u.Path, prefix) {
		return false
	}
	rest := strings.TrimPrefix(u.Path, prefix)
	if rest == "" {
		return false
	}
	for _, segment := range strings.Split(rest, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
		for _, c := range segment {
			if c < 0x20 || c == 0x7f || c == '\\' || c == '?' || c == '#' || c == '%' {
				return false
			}
		}
	}
	return true
}

func (t *ownedGitLabTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL == nil || req.URL.Scheme != "https" || req.URL.Host != t.host ||
		req.URL.User != nil || req.URL.Opaque != "" || req.URL.Fragment != "" ||
		(req.Host != "" && req.Host != t.host) || !validGitLabAPIPath(req.URL, t.apiPrefix) {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, errors.New("gitlab request origin refused")
	}
	if req.ContentLength > gitLabBodyLimit ||
		(req.Body != nil && req.Body != http.NoBody && req.ContentLength <= 0) {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, errors.New("gitlab request body limit exceeded")
	}
	resp, err := t.next.RoundTrip(req)
	if err != nil {
		if req.Context().Err() != nil {
			return nil, req.Context().Err()
		}
		return nil, errors.New("gitlab transport failed")
	}
	if resp.Body == nil {
		return nil, errors.New("gitlab response body unavailable")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_ = resp.Body.Close()
		resp.Body = http.NoBody
		resp.ContentLength = 0
		resp.Header.Del("Content-Length")
		resp.Header.Del("Content-Encoding")
		return resp, nil
	}
	if resp.ContentLength > gitLabBodyLimit {
		_ = resp.Body.Close()
		return nil, errors.New("gitlab response body limit exceeded")
	}
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, gitLabBodyLimit+1))
	closeErr := resp.Body.Close()
	if readErr != nil || closeErr != nil {
		if req.Context().Err() != nil {
			return nil, req.Context().Err()
		}
		return nil, errors.New("gitlab response read failed")
	}
	if int64(len(data)) > gitLabBodyLimit {
		return nil, errors.New("gitlab response body limit exceeded")
	}
	resp.Body = io.NopCloser(bytes.NewReader(data))
	resp.ContentLength = int64(len(data))
	return resp, nil
}

func (t *ownedGitLabTransport) CloseIdleConnections() {
	if closer, ok := t.next.(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
}

func newOwnedGitLabHTTPClient(raw string) (string, *http.Client, error) {
	base, err := canonicalGitLabBase(raw)
	if err != nil {
		return "", nil, err
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", nil, errors.New("gitlab HTTPS endpoint invalid")
	}
	next := &http.Transport{
		DialContext:            (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2:      true,
		MaxIdleConns:           10,
		MaxIdleConnsPerHost:    2,
		IdleConnTimeout:        90 * time.Second,
		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  20 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
	}
	return base, &http.Client{
		Transport: &ownedGitLabTransport{host: u.Host, apiPrefix: u.Path + "/api/v4/", next: next},
		Timeout:   30 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, nil
}

// Safe SDK error classification never includes response body, arbitrary
// provider message, URL, credentials or caller-selected resource names.
func gitLabSDKFailure(ctx context.Context, status int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if status >= 200 && status < 300 {
		return errors.New("gitlab API response unproved")
	}
	if status >= 100 && status <= 599 {
		return fmt.Errorf("gitlab API request failed: HTTP %d", status)
	}
	return errors.New("gitlab API request failed")
}
