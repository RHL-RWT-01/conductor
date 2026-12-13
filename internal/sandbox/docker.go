package sandbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

var _ contracts.SandboxRunner = (*DockerRunner)(nil)

const (
	defaultCPUs        = 2.0
	defaultMemory      = "4g"
	defaultPIDsLimit   = int64(256)
	defaultTimeout     = 10 * time.Minute
	maxCapturedBytes   = 2 << 20 // 2 MiB per stream
	containerCachePath = "/factory-cache"
)

// DefaultLimits returns the ADR-001 MVP container resource guardrails.
func DefaultLimits() contracts.ResourceLimits {
	return contracts.ResourceLimits{
		CPUs:      defaultCPUs,
		Memory:    defaultMemory,
		PIDsLimit: defaultPIDsLimit,
	}
}

// DockerRunner executes commands in ephemeral, resource-capped Docker containers.
type DockerRunner struct {
	dockerBinary string
}

type DockerOption func(*DockerRunner)

func WithDockerBinary(path string) DockerOption {
	return func(r *DockerRunner) {
		r.dockerBinary = path
	}
}

func NewDockerRunner(opts ...DockerOption) *DockerRunner {
	r := &DockerRunner{
		dockerBinary: "docker",
	}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// Bootstrap runs Phase 1 dependency installation with registry network access and
// persists caches under the workspace's sibling cache directory for offline Phase 2 runs.
func (r *DockerRunner) Bootstrap(
	ctx context.Context,
	cfg contracts.SandboxConfig,
	commands []string,
) (contracts.ExecOutput, error) {
	if len(commands) == 0 {
		return contracts.ExecOutput{ExitCode: 0}, nil
	}

	bootstrapCfg := cfg
	if bootstrapCfg.NetworkMode == "" {
		bootstrapCfg.NetworkMode = "bridge"
	}
	bootstrapCfg.ReadOnlyMount = false

	joined := strings.Join(commands, " && ")
	return r.RunCommand(ctx, bootstrapCfg, contracts.CommandSpec{
		Name:    "bootstrap",
		Command: joined,
	})
}

// RunCommand executes a single command inside an isolated Docker container.
// Unless cfg.NetworkMode is explicitly set, Phase 2 commands default to --network=none.
func (r *DockerRunner) RunCommand(
	ctx context.Context,
	cfg contracts.SandboxConfig,
	cmd contracts.CommandSpec,
) (contracts.ExecOutput, error) {
	if strings.TrimSpace(cfg.Image) == "" {
		return contracts.ExecOutput{}, errors.New("sandbox image is required")
	}
	if strings.TrimSpace(cfg.WorkspaceDir) == "" {
		return contracts.ExecOutput{}, errors.New("sandbox workspace directory is required")
	}
	if strings.TrimSpace(cmd.Command) == "" {
		return contracts.ExecOutput{}, errors.New("sandbox command is required")
	}

	absWorkspace, err := filepath.Abs(cfg.WorkspaceDir)
	if err != nil {
		return contracts.ExecOutput{}, fmt.Errorf("resolving workspace path: %w", err)
	}

	cacheDir := siblingCacheDir(absWorkspace)
	if err := os.MkdirAll(cacheDir, 0o750); err != nil {
		return contracts.ExecOutput{}, fmt.Errorf("creating workspace cache dir: %w", err)
	}

	args := BuildDockerArgs(cfg, absWorkspace, cacheDir, cmd)

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	proc := exec.CommandContext(cmdCtx, r.dockerBinary, args...)

	stdout := newCappedBuffer(maxCapturedBytes)
	stderr := newCappedBuffer(maxCapturedBytes)

	var outFlusher, errFlusher interface{ Flush() }
	if cfg.LogSink != nil {
		outStream := newSandboxLineWriter(stdout, "stdout", cfg.LogSink)
		errStream := newSandboxLineWriter(stderr, "stderr", cfg.LogSink)
		proc.Stdout = outStream
		proc.Stderr = errStream
		outFlusher = outStream
		errFlusher = errStream
	} else {
		proc.Stdout = stdout
		proc.Stderr = stderr
	}

	err = proc.Run()
	if outFlusher != nil {
		outFlusher.Flush()
	}
	if errFlusher != nil {
		errFlusher.Flush()
	}
	durationMS := time.Since(start).Milliseconds()

	out := contracts.ExecOutput{
		ExitCode:   0,
		Stdout:     stdout.String(),
		Stderr:     stderr.String(),
		DurationMS: durationMS,
		TimedOut:   errors.Is(cmdCtx.Err(), context.DeadlineExceeded),
	}

	if err == nil {
		return out, nil
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		out.ExitCode = exitErr.ExitCode()
		return out, nil
	}

	out.ExitCode = -1
	return out, fmt.Errorf("executing docker sandbox for %q: %w", cmd.Name, err)
}

// BuildDockerArgs constructs deterministic, hardened `docker run` arguments.
func BuildDockerArgs(
	cfg contracts.SandboxConfig,
	absWorkspace string,
	cacheDir string,
	cmd contracts.CommandSpec,
) []string {
	limits := cfg.Limits
	if limits.CPUs <= 0 {
		limits.CPUs = defaultCPUs
	}
	if limits.Memory == "" {
		limits.Memory = defaultMemory
	}
	if limits.PIDsLimit <= 0 {
		limits.PIDsLimit = defaultPIDsLimit
	}

	networkMode := cfg.NetworkMode
	if networkMode == "" {
		networkMode = "none"
	}

	mountSpec := absWorkspace + ":/workspace"
	if cfg.ReadOnlyMount {
		mountSpec += ":ro"
	}

	workDir := "/workspace"
	if strings.TrimSpace(cmd.WorkDir) != "" {
		workDir = cmd.WorkDir
	}

	args := []string{
		"run",
		"--rm",
		"--init",
		"--cap-drop=ALL",
		"--security-opt=no-new-privileges",
		"--cpus=" + strconv.FormatFloat(limits.CPUs, 'f', -1, 64),
		"--memory=" + limits.Memory,
		"--pids-limit=" + strconv.FormatInt(limits.PIDsLimit, 10),
		"--network=" + networkMode,
	}
	if networkMode == "bridge" {
		// Ensure Linux cloud VMs can reach the host-side Anthropic egress proxy via host.docker.internal.
		args = append(args, "--add-host=host.docker.internal:host-gateway")
	}
	args = append(args,
		"-v", mountSpec,
		"-v", cacheDir+":"+containerCachePath,
		"-w", workDir,
	)
	for _, m := range cfg.ExtraMounts {
		if trimmed := strings.TrimSpace(m); trimmed != "" {
			args = append(args, "-v", trimmed)
		}
	}

	// Deterministic language cache paths shared between Phase 1 bootstrap and Phase 2 verify.
	env := map[string]string{
		"GOMODCACHE":             containerCachePath + "/gomod",
		"GOCACHE":                containerCachePath + "/gocache",
		"npm_config_cache":       containerCachePath + "/npm",
		"PIP_CACHE_DIR":          containerCachePath + "/pip",
		"UV_CACHE_DIR":           containerCachePath + "/uv",
		"UV_PROJECT_ENVIRONMENT": containerCachePath + "/venv",
		"CI":                     "true",
	}
	for k, v := range cfg.Env {
		env[k] = v
	}

	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		args = append(args, "-e", k+"="+env[k])
	}

	args = append(args, cfg.Image, "sh", "-eu", "-c", cmd.Command)
	return args
}

func siblingCacheDir(absWorkspace string) string {
	return filepath.Join(filepath.Dir(absWorkspace), "cache")
}

type cappedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func newCappedBuffer(limit int) *cappedBuffer {
	return &cappedBuffer{limit: limit}
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	origLen := len(p)
	remaining := c.limit - c.buf.Len()
	if remaining <= 0 {
		c.truncated = true
		return origLen, nil
	}
	if len(p) > remaining {
		p = p[:remaining]
		c.truncated = true
	}
	_, _ = c.buf.Write(p)
	return origLen, nil
}

func (c *cappedBuffer) String() string {
	if c.truncated {
		return c.buf.String() + "\n... [output truncated]"
	}
	return c.buf.String()
}

type sandboxLineWriter struct {
	dst     io.Writer
	level   string
	sink    func(stream, level, line string)
	pending bytes.Buffer
}

func newSandboxLineWriter(dst io.Writer, level string, sink func(stream, level, line string)) *sandboxLineWriter {
	return &sandboxLineWriter{
		dst:   dst,
		level: level,
		sink:  sink,
	}
}

func (w *sandboxLineWriter) Write(p []byte) (int, error) {
	n, err := w.dst.Write(p)
	if w.sink != nil && len(p) > 0 {
		w.pending.Write(p)
		for {
			b := w.pending.Bytes()
			idx := bytes.IndexByte(b, '\n')
			if idx < 0 {
				break
			}
			line := strings.TrimRight(string(b[:idx]), "\r")
			w.pending.Next(idx + 1)
			if strings.TrimSpace(line) != "" {
				w.sink("agent", w.level, line)
			}
		}
	}
	return n, err
}

func (w *sandboxLineWriter) Flush() {
	if w.sink == nil {
		return
	}
	line := strings.TrimRight(w.pending.String(), "\r\n")
	w.pending.Reset()
	if strings.TrimSpace(line) != "" {
		w.sink("agent", w.level, line)
	}
}
