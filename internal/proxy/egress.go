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

const (
	defaultAnthropicUpstream = "https://api.anthropic.com"
	defaultOpenAIUpstream    = "https://api.openai.com"
	defaultGeminiUpstream    = "https://generativelanguage.googleapis.com"
)

// MultiProviderConfig holds host-side provider credentials injected strictly outside
// Docker sandbox containers so raw API keys never enter container environments.
type MultiProviderConfig struct {
	AnthropicAPIKey   string
	AnthropicUpstream string
	OpenAIAPIKey      string
	OpenAIUpstream    string
	GeminiAPIKey      string
	GeminiUpstream    string
	ListenAddr        string
}

// EgressProxy runs on the host and forwards ONLY allowlisted provider API paths,
// injecting real credentials on the host side so raw API keys never enter containers.
type EgressProxy struct {
	anthropicUpstream *url.URL
	anthropicKey      string
	openaiUpstream    *url.URL
	openaiKey         string
	geminiUpstream    *url.URL
	geminiKey         string
	listenAddr        string
	transport         http.RoundTripper
	server            *http.Server
	listener          net.Listener
}

type Option func(*EgressProxy)

func WithTransport(rt http.RoundTripper) Option {
	return func(p *EgressProxy) {
		p.transport = rt
	}
}

func WithUpstream(raw string) Option {
	return func(p *EgressProxy) {
		if parsed, err := url.Parse(strings.TrimRight(raw, "/")); err == nil {
			p.anthropicUpstream = parsed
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
	return NewMultiProviderProxy(MultiProviderConfig{
		AnthropicAPIKey: apiKey,
	}, opts...)
}

// NewMultiProviderProxy starts a strict host-side reverse proxy supporting Anthropic,
// OpenAI (Codex), and Google Gemini simultaneously. At least one provider key must be set.
func NewMultiProviderProxy(cfg MultiProviderConfig, opts ...Option) (*EgressProxy, error) {
	aKey := strings.TrimSpace(cfg.AnthropicAPIKey)
	oKey := strings.TrimSpace(cfg.OpenAIAPIKey)
	gKey := strings.TrimSpace(cfg.GeminiAPIKey)
	if aKey == "" && oKey == "" && gKey == "" {
		return nil, errors.New("at least one provider API key is required for egress proxy")
	}

	parseOrDefault := func(raw, def string) (*url.URL, error) {
		u := strings.TrimRight(strings.TrimSpace(raw), "/")
		if u == "" {
			u = def
		}
		return url.Parse(u)
	}

	aUp, err := parseOrDefault(cfg.AnthropicUpstream, defaultAnthropicUpstream)
	if err != nil {
		return nil, fmt.Errorf("parsing anthropic upstream: %w", err)
	}
	oUp, err := parseOrDefault(cfg.OpenAIUpstream, defaultOpenAIUpstream)
	if err != nil {
		return nil, fmt.Errorf("parsing openai upstream: %w", err)
	}
	gUp, err := parseOrDefault(cfg.GeminiUpstream, defaultGeminiUpstream)
	if err != nil {
		return nil, fmt.Errorf("parsing gemini upstream: %w", err)
	}

	listen := strings.TrimSpace(cfg.ListenAddr)
	if listen == "" {
		listen = "127.0.0.1:0"
	}

	p := &EgressProxy{
		anthropicUpstream: aUp,
		anthropicKey:      aKey,
		openaiUpstream:    oUp,
		openaiKey:         oKey,
		geminiUpstream:    gUp,
		geminiKey:         gKey,
		listenAddr:        listen,
	}
	for _, opt := range opts {
		opt(p)
	}
	return p, nil
}

func (p *EgressProxy) HasAnthropic() bool { return p != nil && p.anthropicKey != "" }
func (p *EgressProxy) HasOpenAI() bool    { return p != nil && p.openaiKey != "" }
func (p *EgressProxy) HasGemini() bool    { return p != nil && p.geminiKey != "" }

// Handler returns the strict reverse-proxy HTTP handler (also usable directly in unit tests).
func (p *EgressProxy) Handler() http.Handler {
	anthropicRP := newProviderReverseProxy(p.anthropicUpstream, p.transport, func(req *http.Request) {
		req.Header.Del("Authorization")
		req.Header.Set("x-api-key", p.anthropicKey)
	})
	openaiRP := newProviderReverseProxy(p.openaiUpstream, p.transport, func(req *http.Request) {
		req.Header.Del("x-api-key")
		req.Header.Set("Authorization", "Bearer "+p.openaiKey)
	})
	geminiRP := newProviderReverseProxy(p.geminiUpstream, p.transport, func(req *http.Request) {
		req.Header.Del("Authorization")
		req.Header.Set("x-goog-api-key", p.geminiKey)
		// Strip any placeholder key query parameter sent from inside the container.
		q := req.URL.Query()
		if q.Has("key") {
			q.Del("key")
			req.URL.RawQuery = q.Encode()
		}
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		switch {
		case strings.HasPrefix(path, "/openai/"):
			if p.openaiKey == "" {
				http.Error(w, "openai egress provider not configured", http.StatusForbidden)
				return
			}
			stripped := strings.TrimPrefix(path, "/openai")
			if !isAllowedOpenAIPath(stripped) {
				http.Error(w, "blocked by factory egress policy", http.StatusForbidden)
				return
			}
			r2 := r.Clone(r.Context())
			r2.URL.Path = stripped
			r2.URL.RawPath = ""
			openaiRP.ServeHTTP(w, r2)

		case strings.HasPrefix(path, "/gemini/"):
			if p.geminiKey == "" {
				http.Error(w, "gemini egress provider not configured", http.StatusForbidden)
				return
			}
			stripped := strings.TrimPrefix(path, "/gemini")
			if !isAllowedGeminiPath(stripped) {
				http.Error(w, "blocked by factory egress policy", http.StatusForbidden)
				return
			}
			r2 := r.Clone(r.Context())
			r2.URL.Path = stripped
			r2.URL.RawPath = ""
			geminiRP.ServeHTTP(w, r2)

		case strings.HasPrefix(path, "/anthropic/"):
			if p.anthropicKey == "" {
				http.Error(w, "anthropic egress provider not configured", http.StatusForbidden)
				return
			}
			stripped := strings.TrimPrefix(path, "/anthropic")
			if !isAllowedAnthropicPath(stripped) {
				http.Error(w, "blocked by factory egress policy", http.StatusForbidden)
				return
			}
			r2 := r.Clone(r.Context())
			r2.URL.Path = stripped
			r2.URL.RawPath = ""
			anthropicRP.ServeHTTP(w, r2)

		default:
			if p.anthropicKey == "" || !isAllowedAnthropicPath(path) {
				http.Error(w, "blocked by factory egress policy", http.StatusForbidden)
				return
			}
			anthropicRP.ServeHTTP(w, r)
		}
	})
}

func newProviderReverseProxy(upstream *url.URL, transport http.RoundTripper, injectAuth func(*http.Request)) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(upstream)
			pr.Out.Host = upstream.Host
			injectAuth(pr.Out)
		},
	}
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

func isAllowedOpenAIPath(path string) bool {
	return path == "/v1/responses" ||
		strings.HasPrefix(path, "/v1/responses/") ||
		path == "/v1/chat/completions" ||
		path == "/v1/models"
}

func isAllowedGeminiPath(path string) bool {
	return strings.HasPrefix(path, "/v1beta/models/") ||
		strings.HasPrefix(path, "/v1/models/") ||
		path == "/v1beta/models" ||
		path == "/v1/models"
}
