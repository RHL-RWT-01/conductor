package proxy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"
)

const defaultAnthropicUpstream = "https://api.anthropic.com"

// EgressProxy runs on the host and forwards ONLY allowlisted Anthropic API paths,
// injecting x-api-key on the host side so raw API credentials never enter agent containers.
type EgressProxy struct {
	upstream   *url.URL
	apiKey     string
	listenAddr string
	server     *http.Server
	listener   net.Listener
}

type Option func(*EgressProxy)

func WithUpstream(raw string) Option {
	return func(p *EgressProxy) {
		if parsed, err := url.Parse(strings.TrimRight(raw, "/")); err == nil {
			p.upstream = parsed
		}
	}
}

func WithListenAddr(addr string) Option {
	return func(p *EgressProxy) {
		if strings.TrimSpace(addr) != "" {
			p.listenAddr = addr
		}
	}
}

func NewAnthropicProxy(apiKey string, opts ...Option) (*EgressProxy, error) {
	if strings.TrimSpace(apiKey) == "" {
		return nil, errors.New("apiKey is required for Anthropic egress proxy")
	}
	parsed, err := url.Parse(defaultAnthropicUpstream)
	if err != nil {
		return nil, err
	}

	p := &EgressProxy{
		upstream:   parsed,
		apiKey:     strings.TrimSpace(apiKey),
		listenAddr: "127.0.0.1:0",
	}
	for _, opt := range opts {
		opt(p)
	}
	return p, nil
}

// Handler returns the strict reverse-proxy HTTP handler (also usable directly in unit tests).
func (p *EgressProxy) Handler() http.Handler {
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(p.upstream)
			pr.Out.Host = p.upstream.Host
			// Strip any untrusted key sent from inside the container and inject the real host key.
			pr.Out.Header.Del("Authorization")
			pr.Out.Header.Set("x-api-key", p.apiKey)
		},
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isAllowedAnthropicPath(r.URL.Path) {
			http.Error(w, "blocked by factory egress policy", http.StatusForbidden)
			return
		}
		rp.ServeHTTP(w, r)
	})
}

// Start binds the proxy listener and serves until Close is called.
func (p *EgressProxy) Start() (string, error) {
	ln, err := net.Listen("tcp", p.listenAddr)
	if err != nil {
		return "", fmt.Errorf("listening on %s: %w", p.listenAddr, err)
	}
	p.listener = ln
	p.server = &http.Server{
		Handler:           p.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		_ = p.server.Serve(ln)
	}()

	return "http://" + ln.Addr().String(), nil
}

// ContainerBaseURL rewrites localhost/127.0.0.1 to host.docker.internal for Docker containers.
func ContainerBaseURL(hostURL string) string {
	parsed, err := url.Parse(hostURL)
	if err != nil {
		return hostURL
	}
	host := parsed.Hostname()
	if host == "127.0.0.1" || host == "localhost" || host == "0.0.0.0" || host == "::1" {
		parsed.Host = "host.docker.internal:" + parsed.Port()
	}
	return parsed.String()
}

func (p *EgressProxy) Close(ctx context.Context) error {
	if p.server == nil {
		return nil
	}
	return p.server.Shutdown(ctx)
}

func isAllowedAnthropicPath(path string) bool {
	return path == "/v1/messages" ||
		strings.HasPrefix(path, "/v1/messages/") ||
		path == "/v1/models"
}
