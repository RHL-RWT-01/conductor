package agent

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// lineStreamingWriter buffers output up to limit while streaming each completed line
// to an optional live LogSink callback.
type lineStreamingWriter struct {
	mu      sync.Mutex
	buf     *bytes.Buffer
	limit   int
	pending strings.Builder
	stream  string
	level   string
	sink    func(stream, level, line string)
}

func newLineStreamingWriter(
	buf *bytes.Buffer,
	limit int,
	stream string,
	level string,
	sink func(stream, level, line string),
) *lineStreamingWriter {
	return &lineStreamingWriter{
		buf:    buf,
		limit:  limit,
		stream: stream,
		level:  level,
		sink:   sink,
	}
}

func (w *lineStreamingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	orig := len(p)
	rem := w.limit - w.buf.Len()
	if rem > 0 {
		chunk := p
		if len(chunk) > rem {
			chunk = chunk[:rem]
		}
		_, _ = w.buf.Write(chunk)
	}

	if w.sink != nil {
		w.pending.Write(p)
		s := w.pending.String()
		for {
			idx := strings.IndexByte(s, '\n')
			if idx < 0 {
				break
			}
			line := strings.TrimRight(s[:idx], "\r")
			s = s[idx+1:]
			if strings.TrimSpace(line) != "" {
				if len(line) > 2000 {
					line = line[:2000] + "..."
				}
				w.sink(w.stream, w.level, line)
			}
		}
		w.pending.Reset()
		w.pending.WriteString(s)
	}

	return orig, nil
}

func (w *lineStreamingWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.sink == nil {
		return
	}
	if line := strings.TrimSpace(w.pending.String()); line != "" {
		if len(line) > 2000 {
			line = line[:2000] + "..."
		}
		w.sink(w.stream, w.level, line)
	}
	w.pending.Reset()
}

// FindCLIBinary checks an explicit env var, then PATH, then common macOS/Linux user bin dirs.
func FindCLIBinary(envVar, name string) string {
	if envVar != "" {
		if explicit := strings.TrimSpace(os.Getenv(envVar)); explicit != "" {
			if info, err := os.Stat(explicit); err == nil && !info.IsDir() {
				return explicit
			}
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	home, err := os.UserHomeDir()
	candidates := []string{
		"/opt/homebrew/bin/" + name,
		"/usr/local/bin/" + name,
	}
	if err == nil && home != "" {
		candidates = append([]string{
			filepath.Join(home, ".local", "bin", name),
			filepath.Join(home, ".npm-global", "bin", name),
		}, candidates...)
	}
	for _, c := range candidates {
		if info, statErr := os.Stat(c); statErr == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}
