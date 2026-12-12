package artifacts

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

var _ contracts.ArtifactStore = (*LocalStore)(nil)

const fileURIPrefix = "file://"

// LocalStore stores unstructured artifacts (raw logs, diffs) on the local filesystem.
type LocalStore struct {
	rootDir string
}

// NewLocalStore creates a LocalStore rooted at rootDir.
func NewLocalStore(rootDir string) (*LocalStore, error) {
	if strings.TrimSpace(rootDir) == "" {
		return nil, errors.New("artifact store rootDir is required")
	}

	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, fmt.Errorf("resolving artifact rootDir: %w", err)
	}
	if err := os.MkdirAll(absRoot, 0o750); err != nil {
		return nil, fmt.Errorf("creating artifact rootDir: %w", err)
	}

	return &LocalStore{rootDir: absRoot}, nil
}

func (s *LocalStore) Put(ctx context.Context, key string, data []byte, _ string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}

	fullPath, err := s.resolvePath(key)
	if err != nil {
		return "", err
	}

	parent := filepath.Dir(fullPath)
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return "", fmt.Errorf("creating artifact directory: %w", err)
	}

	tmp, err := os.CreateTemp(parent, ".artifact-*")
	if err != nil {
		return "", fmt.Errorf("creating temp artifact file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("writing artifact data: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("closing temp artifact file: %w", err)
	}
	if err := os.Rename(tmpPath, fullPath); err != nil {
		return "", fmt.Errorf("committing artifact file: %w", err)
	}
	cleanupTmp = false

	return fileURIPrefix + fullPath, nil
}

func (s *LocalStore) Get(ctx context.Context, uri string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	fullPath, err := s.pathFromURI(uri)
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, fmt.Errorf("reading artifact %q: %w", uri, err)
	}
	return data, nil
}

func (s *LocalStore) Delete(ctx context.Context, uri string) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	fullPath, err := s.pathFromURI(uri)
	if err != nil {
		return err
	}

	if err := os.Remove(fullPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("deleting artifact %q: %w", uri, err)
	}
	return nil
}

func (s *LocalStore) resolvePath(key string) (string, error) {
	cleaned := filepath.Clean(strings.TrimSpace(key))
	if cleaned == "" || cleaned == "." || filepath.IsAbs(cleaned) {
		return "", fmt.Errorf("invalid artifact key %q", key)
	}

	candidate := filepath.Join(s.rootDir, cleaned)
	return s.ensureContained(candidate)
}

func (s *LocalStore) pathFromURI(uri string) (string, error) {
	if !strings.HasPrefix(uri, fileURIPrefix) {
		return "", fmt.Errorf("unsupported artifact URI %q", uri)
	}
	rawPath := strings.TrimPrefix(uri, fileURIPrefix)
	return s.ensureContained(filepath.Clean(rawPath))
}

func (s *LocalStore) ensureContained(candidate string) (string, error) {
	rel, err := filepath.Rel(s.rootDir, candidate)
	if err != nil {
		return "", fmt.Errorf("checking artifact path containment: %w", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("artifact path escapes root directory: %q", candidate)
	}
	return candidate, nil
}
