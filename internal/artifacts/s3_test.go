package artifacts

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestS3StoreSigV4PutGetDeleteRoundTrip(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{}
	var lastAuth, lastContentSHA string

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			mu.Lock()
			defer mu.Unlock()
			lastAuth = r.Header.Get("Authorization")
			lastContentSHA = r.Header.Get("X-Amz-Content-Sha256")
			switch r.Method {
			case http.MethodPut:
				b, _ := io.ReadAll(r.Body)
				objects[r.URL.Path] = b
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
			case http.MethodGet:
				b, ok := objects[r.URL.Path]
				if !ok {
					return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("not found")), Header: make(http.Header)}, nil
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(b))), Header: make(http.Header)}, nil
			case http.MethodDelete:
				delete(objects, r.URL.Path)
				return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
			default:
				return &http.Response{StatusCode: http.StatusMethodNotAllowed, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
			}
		}),
	}

	st, err := NewS3Store(S3Config{
		Bucket:          "conductor-artifacts",
		Region:          "auto",
		Endpoint:        "https://r2.example.com",
		Prefix:          "prod",
		AccessKeyID:     "AKIAEXAMPLE",
		SecretAccessKey: "secret-example-key",
		HTTPClient:      client,
	})
	if err != nil {
		t.Fatalf("NewS3Store: %v", err)
	}

	ctx := context.Background()
	uri, err := st.Put(ctx, "tasks/task_1/diff.patch", []byte("+hello world\n"), "text/x-diff")
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	if uri != "s3://conductor-artifacts/prod/tasks/task_1/diff.patch" {
		t.Fatalf("unexpected URI: %q", uri)
	}
	if !strings.HasPrefix(lastAuth, "AWS4-HMAC-SHA256 Credential=AKIAEXAMPLE/") {
		t.Fatalf("expected SigV4 Authorization header, got %q", lastAuth)
	}
	if len(lastContentSHA) != 64 {
		t.Fatalf("expected 64-char sha256 header, got %q", lastContentSHA)
	}

	got, err := st.Get(ctx, uri)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if string(got) != "+hello world\n" {
		t.Fatalf("got = %q", string(got))
	}

	if err := st.Delete(ctx, uri); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := st.Get(ctx, uri); err == nil {
		t.Fatal("expected error after Delete")
	}
}
