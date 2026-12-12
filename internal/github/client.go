package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

var _ contracts.GitHubClient = (*Client)(nil)

const (
	defaultBaseURL = "https://api.github.com"
	defaultTimeout = 30 * time.Second
)

// TokenProvider resolves a GitHub authentication token on demand.
type TokenProvider func(ctx context.Context) (string, error)

// Client implements contracts.GitHubClient over GitHub's REST API.
type Client struct {
	baseURL       string
	httpClient    *http.Client
	tokenProvider TokenProvider
}

type Option func(*Client)

func WithBaseURL(raw string) Option {
	return func(c *Client) {
		c.baseURL = strings.TrimRight(raw, "/")
	}
}

func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		c.httpClient = hc
	}
}

func WithToken(token string) Option {
	return func(c *Client) {
		c.tokenProvider = func(context.Context) (string, error) {
			return strings.TrimSpace(token), nil
		}
	}
}

func WithTokenProvider(provider TokenProvider) Option {
	return func(c *Client) {
		c.tokenProvider = provider
	}
}

// NewClient creates a GitHub REST client. By default it resolves tokens from
// GITHUB_TOKEN, GH_TOKEN, or `gh auth token`.
func NewClient(opts ...Option) *Client {
	c := &Client{
		baseURL: defaultBaseURL,
		httpClient: &http.Client{
			Timeout: defaultTimeout,
		},
		tokenProvider: DefaultTokenProvider,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

var (
	envAppOnce   sync.Once
	envAppSource *AppTokenSource
	envAppErr    error
)

// DefaultTokenProvider checks GitHub App credentials first (GITHUB_APP_ID + GITHUB_APP_INSTALLATION_ID),
// then GITHUB_TOKEN, GH_TOKEN, and finally `gh auth token`.
// An empty token is returned without error for unauthenticated public repository reads.
func DefaultTokenProvider(ctx context.Context) (string, error) {
	if os.Getenv("GITHUB_APP_ID") != "" && os.Getenv("GITHUB_APP_INSTALLATION_ID") != "" {
		envAppOnce.Do(func() {
			envAppSource, envAppErr = NewAppTokenSourceFromEnv()
		})
		if envAppErr != nil {
			return "", envAppErr
		}
		if envAppSource != nil {
			return envAppSource.Token(ctx)
		}
	}

	if tok := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); tok != "" {
		return tok, nil
	}
	if tok := strings.TrimSpace(os.Getenv("GH_TOKEN")); tok != "" {
		return tok, nil
	}

	ghPath, err := exec.LookPath("gh")
	if err != nil {
		return "", nil
	}

	cmdCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	out, err := exec.CommandContext(cmdCtx, ghPath, "auth", "token").Output()
	if err != nil {
		return "", nil
	}
	return strings.TrimSpace(string(out)), nil
}

// ParseRepoSlug splits "owner/name" (or a GitHub URL) into owner and repo name.
func ParseRepoSlug(input string) (string, string, error) {
	s := strings.TrimSpace(input)
	s = strings.TrimPrefix(s, "https://github.com/")
	s = strings.TrimPrefix(s, "http://github.com/")
	s = strings.TrimPrefix(s, "git@github.com:")
	s = strings.TrimSuffix(s, ".git")
	s = strings.Trim(s, "/")

	parts := strings.Split(s, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("invalid repository slug %q: expected owner/name", input)
	}
	return parts[0], parts[1], nil
}

func (c *Client) GetRepository(ctx context.Context, owner, name string) (contracts.GitHubRepo, error) {
	var payload struct {
		Name          string `json:"name"`
		FullName      string `json:"full_name"`
		CloneURL      string `json:"clone_url"`
		DefaultBranch string `json:"default_branch"`
		Private       bool   `json:"private"`
		HTMLURL       string `json:"html_url"`
		Owner         struct {
			Login string `json:"login"`
		} `json:"owner"`
	}

	endpoint := fmt.Sprintf("/repos/%s/%s", url.PathEscape(owner), url.PathEscape(name))
	if err := c.doJSON(ctx, http.MethodGet, endpoint, nil, &payload); err != nil {
		return contracts.GitHubRepo{}, err
	}

	return contracts.GitHubRepo{
		Owner:         payload.Owner.Login,
		Name:          payload.Name,
		FullName:      payload.FullName,
		CloneURL:      payload.CloneURL,
		DefaultBranch: payload.DefaultBranch,
		Private:       payload.Private,
		HTMLURL:       payload.HTMLURL,
	}, nil
}

func (c *Client) GetIssue(ctx context.Context, owner, name string, number int) (contracts.GitHubIssue, error) {
	var payload apiIssue
	endpoint := fmt.Sprintf("/repos/%s/%s/issues/%d", url.PathEscape(owner), url.PathEscape(name), number)
	if err := c.doJSON(ctx, http.MethodGet, endpoint, nil, &payload); err != nil {
		return contracts.GitHubIssue{}, err
	}
	return payload.toContract(), nil
}

func (c *Client) ListIssues(
	ctx context.Context,
	owner string,
	name string,
	filter contracts.IssueFilter,
) ([]contracts.GitHubIssue, error) {
	q := url.Values{}
	state := filter.State
	if state == "" {
		state = "open"
	}
	q.Set("state", state)
	if filter.Limit > 0 {
		q.Set("per_page", strconv.Itoa(filter.Limit))
	}

	endpoint := fmt.Sprintf(
		"/repos/%s/%s/issues?%s",
		url.PathEscape(owner),
		url.PathEscape(name),
		q.Encode(),
	)

	var raw []apiIssue
	if err := c.doJSON(ctx, http.MethodGet, endpoint, nil, &raw); err != nil {
		return nil, err
	}

	issues := make([]contracts.GitHubIssue, 0, len(raw))
	for _, item := range raw {
		if item.PullRequest != nil {
			continue
		}
		issues = append(issues, item.toContract())
	}
	return issues, nil
}

func (c *Client) CreateDraftPullRequest(
	ctx context.Context,
	req contracts.CreatePRRequest,
) (contracts.GitHubPR, error) {
	body := map[string]any{
		"title": req.Title,
		"body":  req.Body,
		"head":  req.Head,
		"base":  req.Base,
		"draft": true,
	}

	var payload struct {
		Number  int    `json:"number"`
		HTMLURL string `json:"html_url"`
		State   string `json:"state"`
		Draft   bool   `json:"draft"`
		Head    struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}

	endpoint := fmt.Sprintf("/repos/%s/%s/pulls", url.PathEscape(req.Owner), url.PathEscape(req.Repo))
	if err := c.doJSON(ctx, http.MethodPost, endpoint, body, &payload); err != nil {
		return contracts.GitHubPR{}, err
	}

	return contracts.GitHubPR{
		Number:  payload.Number,
		URL:     payload.HTMLURL,
		State:   payload.State,
		Draft:   payload.Draft,
		HeadSHA: payload.Head.SHA,
	}, nil
}

func (c *Client) CreateIssueComment(
	ctx context.Context,
	owner string,
	name string,
	number int,
	body string,
) error {
	endpoint := fmt.Sprintf("/repos/%s/%s/issues/%d/comments", url.PathEscape(owner), url.PathEscape(name), number)
	return c.doJSON(ctx, http.MethodPost, endpoint, map[string]string{"body": body}, nil)
}

func (c *Client) CreateCheckRun(
	ctx context.Context,
	req contracts.CheckRunRequest,
) (contracts.GitHubCheckRun, error) {
	status := req.Status
	if status == "" {
		status = "completed"
	}
	payload := map[string]any{
		"name":     req.Name,
		"head_sha": req.HeadSHA,
		"status":   status,
		"output": map[string]string{
			"title":   req.Title,
			"summary": req.Summary,
			"text":    req.Text,
		},
	}
	if req.Conclusion != "" && status == "completed" {
		payload["conclusion"] = req.Conclusion
	}

	var resp struct {
		ID      int64  `json:"id"`
		HTMLURL string `json:"html_url"`
		Status  string `json:"status"`
	}
	endpoint := fmt.Sprintf("/repos/%s/%s/check-runs", url.PathEscape(req.Owner), url.PathEscape(req.Repo))
	if err := c.doJSON(ctx, http.MethodPost, endpoint, payload, &resp); err != nil {
		return contracts.GitHubCheckRun{}, err
	}
	return contracts.GitHubCheckRun{
		ID:      resp.ID,
		HTMLURL: resp.HTMLURL,
		Status:  resp.Status,
	}, nil
}

func (c *Client) GetCloneToken(ctx context.Context, _, _ string) (string, error) {
	if c.tokenProvider == nil {
		return "", nil
	}
	return c.tokenProvider(ctx)
}

type apiIssue struct {
	Number      int    `json:"number"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	State       string `json:"state"`
	HTMLURL     string `json:"html_url"`
	PullRequest any    `json:"pull_request,omitempty"`
	Labels      []struct {
		Name string `json:"name"`
	} `json:"labels"`
}

func (i apiIssue) toContract() contracts.GitHubIssue {
	labels := make([]string, 0, len(i.Labels))
	for _, l := range i.Labels {
		labels = append(labels, l.Name)
	}
	return contracts.GitHubIssue{
		Number: i.Number,
		Title:  i.Title,
		Body:   i.Body,
		State:  i.State,
		URL:    i.HTMLURL,
		Labels: labels,
	}
}

func (c *Client) doJSON(
	ctx context.Context,
	method string,
	endpoint string,
	reqBody any,
	respTarget any,
) error {
	var bodyReader io.Reader
	if reqBody != nil {
		encoded, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("marshaling GitHub request: %w", err)
		}
		bodyReader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+endpoint, bodyReader)
	if err != nil {
		return fmt.Errorf("creating GitHub request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "engineering-factory/0.1")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	if c.tokenProvider != nil {
		token, err := c.tokenProvider(ctx)
		if err != nil {
			return fmt.Errorf("resolving GitHub token: %w", err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("calling GitHub API %s %s: %w", method, endpoint, err)
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, 4<<20)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return fmt.Errorf("reading GitHub API response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(raw))
		if len(msg) > 512 {
			msg = msg[:512]
		}
		return fmt.Errorf("GitHub API %s %s failed (%d): %s", method, endpoint, resp.StatusCode, msg)
	}

	if respTarget == nil || len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, respTarget); err != nil {
		return fmt.Errorf("decoding GitHub API response: %w", err)
	}
	return nil
}

// ErrMissingToken indicates an authenticated operation lacked credentials.
var ErrMissingToken = errors.New("GitHub token is not configured")
