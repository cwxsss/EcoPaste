package webdav

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultHTTPTimeout = 30 * time.Second

// ErrAuthentication marks an HTTP response that requires corrected WebDAV
// credentials. Callers use it to pause automatic retries temporarily.
var ErrAuthentication = errors.New("WebDAV authentication failed")

// Client performs WebDAV requests using Basic authentication.
type Client struct {
	httpClient *http.Client
	baseURL    *url.URL
	authHeader string
}

// NewClient constructs a WebDAV client with normalized trailing slash on endpoint.
func NewClient(endpoint, username, password string) (*Client, error) {
	trimmed := strings.TrimSpace(endpoint)
	if trimmed == "" {
		return nil, errors.New("WebDAV server URL cannot be empty")
	}
	if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
		trimmed = "https://" + trimmed
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid WebDAV server URL: %w", err)
	}
	if !strings.HasSuffix(parsed.Path, "/") {
		parsed.Path += "/"
	}
	creds := base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
	return &Client{
		httpClient: &http.Client{Timeout: defaultHTTPTimeout},
		baseURL:    parsed,
		authHeader: "Basic " + creds,
	}, nil
}

func (c *Client) buildURL(relativePath string) (string, error) {
	clean := strings.TrimLeft(relativePath, "/")
	rel, err := url.Parse(clean)
	if err != nil {
		return "", fmt.Errorf("build WebDAV URL: %w", err)
	}
	return c.baseURL.ResolveReference(rel).String(), nil
}

func (c *Client) newRequest(ctx context.Context, method, rawURL string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", c.authHeader)
	return req, nil
}

// TestConnection verifies reachability and credentials against the server root.
func (c *Client) TestConnection(ctx context.Context) error {
	req, err := c.newRequest(ctx, "PROPFIND", c.baseURL.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Depth", "0")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("connect to WebDAV server: %w", err)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("%w; check username and password", ErrAuthentication)
	}
	return fmt.Errorf("WebDAV connection failed: %s", FormatHTTPError(resp.StatusCode, string(body)))
}

// EnsureDir creates each path component on the remote WebDAV server if missing.
func (c *Client) EnsureDir(ctx context.Context, dirPath string) error {
	trimmed := strings.Trim(strings.TrimSpace(dirPath), "/")
	if trimmed == "" {
		return nil
	}
	parts := strings.Split(trimmed, "/")
	current := ""
	for _, part := range parts {
		if part == "" {
			continue
		}
		current += part + "/"
		targetURL, err := c.buildURL(current)
		if err != nil {
			return err
		}
		propReq, err := c.newRequest(ctx, "PROPFIND", targetURL, nil)
		if err != nil {
			return err
		}
		propReq.Header.Set("Depth", "0")
		propResp, err := c.httpClient.Do(propReq)
		if err == nil {
			_ = propResp.Body.Close()
			if propResp.StatusCode == http.StatusUnauthorized || propResp.StatusCode == http.StatusForbidden {
				return fmt.Errorf("%w; check username and password", ErrAuthentication)
			}
			if (propResp.StatusCode >= 200 && propResp.StatusCode < 300) || propResp.StatusCode == http.StatusMultiStatus {
				continue
			}
		}
		mkReq, err := c.newRequest(ctx, "MKCOL", targetURL, nil)
		if err != nil {
			return err
		}
		mkResp, err := c.httpClient.Do(mkReq)
		if err != nil {
			return fmt.Errorf("create WebDAV directory %s: %w", current, err)
		}
		body, _ := io.ReadAll(io.LimitReader(mkResp.Body, 4096))
		_ = mkResp.Body.Close()
		if mkResp.StatusCode >= 200 && mkResp.StatusCode < 300 ||
			mkResp.StatusCode == http.StatusCreated ||
			mkResp.StatusCode == http.StatusMethodNotAllowed {
			continue
		}
		if mkResp.StatusCode == http.StatusUnauthorized || mkResp.StatusCode == http.StatusForbidden {
			return fmt.Errorf("%w; check username and password", ErrAuthentication)
		}
		return fmt.Errorf("create WebDAV directory %s: %s", current, FormatHTTPError(mkResp.StatusCode, string(body)))
	}
	return nil
}

// Put uploads bytes to relativePath with contentType.
func (c *Client) Put(ctx context.Context, relativePath string, data []byte, contentType string) error {
	targetURL, err := c.buildURL(relativePath)
	if err != nil {
		return err
	}
	req, err := c.newRequest(ctx, http.MethodPut, targetURL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("WebDAV upload failed: %w", err)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("WebDAV upload failed: %w; check username and password", ErrAuthentication)
	}
	return fmt.Errorf("WebDAV upload failed: %s", FormatHTTPError(resp.StatusCode, string(body)))
}

// Get downloads relativePath. It returns nil, nil when the remote file is 404.
func (c *Client) Get(ctx context.Context, relativePath string) ([]byte, error) {
	targetURL, err := c.buildURL(relativePath)
	if err != nil {
		return nil, err
	}
	req, err := c.newRequest(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("WebDAV download failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read WebDAV response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return nil, fmt.Errorf("WebDAV download failed: %w; check username and password", ErrAuthentication)
		}
		return nil, fmt.Errorf("WebDAV download failed: %s", FormatHTTPError(resp.StatusCode, string(data)))
	}
	return data, nil
}

// NormalizeDir returns a slash-free remote directory name, defaulting to EcoPaste.
func NormalizeDir(dir string) string {
	trimmed := strings.Trim(strings.TrimSpace(dir), "/")
	if trimmed == "" {
		return "EcoPaste"
	}
	return trimmed
}

// FormatHTTPError avoids dumping raw HTML error pages into user-facing notices.
func FormatHTTPError(status int, body string) string {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return fmt.Sprintf("HTTP %d", status)
	}
	if strings.Contains(trimmed, "<html") || strings.Contains(trimmed, "<!DOCTYPE") || strings.Contains(trimmed, "<body") {
		switch status {
		case http.StatusInternalServerError:
			return "HTTP 500 (server internal error)"
		case http.StatusForbidden:
			return "HTTP 403 (forbidden)"
		case http.StatusNotFound:
			return "HTTP 404 (not found)"
		}
		if start := strings.Index(trimmed, "<title>"); start >= 0 {
			rest := trimmed[start+len("<title>"):]
			if end := strings.Index(rest, "</title>"); end >= 0 {
				return fmt.Sprintf("HTTP %d: %s", status, strings.TrimSpace(rest[:end]))
			}
		}
		return fmt.Sprintf("HTTP %d (HTML error response)", status)
	}
	return fmt.Sprintf("HTTP %d: %s", status, trimmed)
}
