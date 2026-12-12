package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

func TestParseRepoSlug(t *testing.T) {
	tests := []struct {
		input     string
		wantOwner string
		wantName  string
		wantErr   bool
	}{
		{input: "octocat/hello-world", wantOwner: "octocat", wantName: "hello-world"},
		{input: "https://github.com/octocat/hello-world.git", wantOwner: "octocat", wantName: "hello-world"},
		{input: "git@github.com:octocat/hello-world.git", wantOwner: "octocat", wantName: "hello-world"},
		{input: "invalid-slug", wantErr: true},
		{input: "a/b/c", wantErr: true},
	}

	for _, tc := range tests {
		owner, name, err := ParseRepoSlug(tc.input)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("ParseRepoSlug(%q) expected error", tc.input)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParseRepoSlug(%q) unexpected error: %v", tc.input, err)
		}
		if owner != tc.wantOwner || name != tc.wantName {
			t.Fatalf("ParseRepoSlug(%q) = (%q, %q), want (%q, %q)", tc.input, owner, name, tc.wantOwner, tc.wantName)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestClientGetRepositoryAndDraftPR(t *testing.T) {
	var seenAuth string
	var seenDraft bool

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/demo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name":           "demo",
				"full_name":      "acme/demo",
				"clone_url":      "https://github.com/acme/demo.git",
				"default_branch": "main",
				"private":        true,
				"html_url":       "https://github.com/acme/demo",
				"owner":          map[string]string{"login": "acme"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/demo/pulls":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			seenDraft, _ = body["draft"].(bool)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":   42,
				"html_url": "https://github.com/acme/demo/pull/42",
				"state":    "open",
				"draft":    true,
				"head":     map[string]string{"sha": "deadbeef"},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	hc := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, r)
			return rec.Result(), nil
		}),
	}

	client := NewClient(
		WithBaseURL("https://api.github.test"),
		WithHTTPClient(hc),
		WithToken("ghp_test_token"),
	)

	repo, err := client.GetRepository(context.Background(), "acme", "demo")
	if err != nil {
		t.Fatalf("GetRepository: %v", err)
	}
	if seenAuth != "Bearer ghp_test_token" {
		t.Fatalf("Authorization header = %q, want Bearer token", seenAuth)
	}
	if repo.FullName != "acme/demo" || repo.DefaultBranch != "main" {
		t.Fatalf("unexpected repo: %+v", repo)
	}

	pr, err := client.CreateDraftPullRequest(context.Background(), contracts.CreatePRRequest{
		Owner: "acme",
		Repo:  "demo",
		Title: "Fix bug",
		Body:  "Details",
		Head:  "factory/fix-bug",
		Base:  "main",
	})
	if err != nil {
		t.Fatalf("CreateDraftPullRequest: %v", err)
	}
	if !seenDraft || !pr.Draft || pr.Number != 42 {
		t.Fatalf("expected draft PR #42, got %+v (seenDraft=%v)", pr, seenDraft)
	}
}
