package repo

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const (
	defaultMaxTreeFiles    = 200
	defaultMaxSnippets     = 8
	defaultMaxSnippetBytes = 4096
	defaultMaxTotalBytes   = 32768
	maxInspectFileSize     = 256 << 10 // 256 KiB
)

var (
	pathHintRegex = regexp.MustCompile(`[A-Za-z0-9_./-]+\.[A-Za-z0-9]{1,8}`)
	stopwords     = map[string]bool{
		"the": true, "and": true, "for": true, "with": true, "that": true,
		"this": true, "from": true, "into": true, "when": true, "then": true,
		"should": true, "would": true, "could": true, "have": true, "has": true,
		"are": true, "was": true, "were": true, "not": true, "but": true,
		"all": true, "any": true, "can": true, "use": true, "add": true,
		"fix": true, "bug": true, "issue": true, "feature": true, "update": true,
		"change": true, "make": true, "need": true, "want": true, "also": true,
		"only": true, "more": true, "some": true, "such": true, "than": true,
		"will": true, "does": true, "don": true, "after": true, "before": true,
	}
	ignoredDirs = map[string]bool{
		".git":         true,
		"node_modules": true,
		"vendor":       true,
		".venv":        true,
		"venv":         true,
		"__pycache__":  true,
		"bin":          true,
		"dist":         true,
		"build":        true,
		".next":        true,
		"coverage":     true,
	}
	ignoredExts = map[string]bool{
		".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
		".ico": true, ".pdf": true, ".zip": true, ".tar": true, ".gz": true,
		".exe": true, ".bin": true, ".so": true, ".dylib": true, ".woff": true,
		".woff2": true, ".ttf": true, ".eot": true, ".sum": true, ".lock": true,
	}
)

type ContextOptions struct {
	Title           string
	Description     string
	MaxTreeFiles    int
	MaxSnippets     int
	MaxSnippetBytes int
	MaxTotalBytes   int
}

type FileSnippet struct {
	Path      string   `json:"path"`
	Score     int      `json:"score"`
	Reasons   []string `json:"reasons"`
	Snippet   string   `json:"snippet"`
	Truncated bool     `json:"truncated"`
}

// RepoContext is the bounded, deterministic repository context fed into Stage 2 planning.
type RepoContext struct {
	FileTree      []string      `json:"file_tree"`
	Keywords      []string      `json:"keywords"`
	PathHints     []string      `json:"path_hints"`
	RelevantFiles []FileSnippet `json:"relevant_files"`
}

// GatherContext walks repoDir deterministically and selects the smallest high-signal
// set of source files relevant to the issue title and description.
func GatherContext(ctx context.Context, repoDir string, opts ContextOptions) (RepoContext, error) {
	if err := ctx.Err(); err != nil {
		return RepoContext{}, err
	}
	if strings.TrimSpace(repoDir) == "" {
		return RepoContext{}, errors.New("repoDir is required")
	}

	maxTree := opts.MaxTreeFiles
	if maxTree <= 0 {
		maxTree = defaultMaxTreeFiles
	}
	maxSnippets := opts.MaxSnippets
	if maxSnippets <= 0 {
		maxSnippets = defaultMaxSnippets
	}
	maxSnippetBytes := opts.MaxSnippetBytes
	if maxSnippetBytes <= 0 {
		maxSnippetBytes = defaultMaxSnippetBytes
	}
	maxTotalBytes := opts.MaxTotalBytes
	if maxTotalBytes <= 0 {
		maxTotalBytes = defaultMaxTotalBytes
	}

	combinedQuery := opts.Title + "\n" + opts.Description
	pathHints := extractPathHints(combinedQuery)
	keywords := extractKeywords(combinedQuery)

	type scoredFile struct {
		relPath string
		absPath string
		score   int
		reasons []string
		content []byte
	}

	tree := []string{}
	scored := []scoredFile{}

	err := filepath.WalkDir(repoDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			if path != repoDir && ignoredDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}

		rel, err := filepath.Rel(repoDir, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)

		if len(tree) < maxTree {
			tree = append(tree, rel)
		}

		if shouldSkipFile(rel) {
			return nil
		}

		info, err := d.Info()
		if err != nil || info.Size() == 0 || info.Size() > maxInspectFileSize {
			return nil
		}

		score, reasons, content := scoreFile(rel, path, pathHints, keywords)
		if score > 0 {
			scored = append(scored, scoredFile{
				relPath: rel,
				absPath: path,
				score:   score,
				reasons: reasons,
				content: content,
			})
		}
		return nil
	})
	if err != nil {
		return RepoContext{}, err
	}

	slices.Sort(tree)
	slices.SortFunc(scored, func(a, b scoredFile) int {
		if a.score != b.score {
			return b.score - a.score
		}
		return strings.Compare(a.relPath, b.relPath)
	})

	relevant := make([]FileSnippet, 0, min(len(scored), maxSnippets))
	totalBytes := 0
	for _, sf := range scored {
		if len(relevant) >= maxSnippets || totalBytes >= maxTotalBytes {
			break
		}
		data := sf.content
		if data == nil {
			var err error
			data, err = os.ReadFile(sf.absPath)
			if err != nil || isBinary(data) {
				continue
			}
		}

		budget := min(maxSnippetBytes, maxTotalBytes-totalBytes)
		truncated := false
		if len(data) > budget {
			data = data[:budget]
			truncated = true
		}
		totalBytes += len(data)

		relevant = append(relevant, FileSnippet{
			Path:      sf.relPath,
			Score:     sf.score,
			Reasons:   sf.reasons,
			Snippet:   string(data),
			Truncated: truncated,
		})
	}

	return RepoContext{
		FileTree:      tree,
		Keywords:      keywords,
		PathHints:     pathHints,
		RelevantFiles: relevant,
	}, nil
}

func scoreFile(relPath, absPath string, pathHints, keywords []string) (int, []string, []byte) {
	score := 0
	reasons := []string{}
	lowerPath := strings.ToLower(relPath)

	for _, hint := range pathHints {
		lowerHint := strings.ToLower(hint)
		if lowerPath == lowerHint || strings.HasSuffix(lowerPath, "/"+lowerHint) {
			score += 50
			reasons = append(reasons, "explicit path match: "+hint)
		}
	}

	pathMatches := 0
	for _, kw := range keywords {
		if strings.Contains(lowerPath, kw) {
			pathMatches++
		}
	}
	if pathMatches > 0 {
		score += pathMatches * 10
		reasons = append(reasons, "path keyword match")
	}

	data, err := os.ReadFile(absPath)
	if err != nil || isBinary(data) {
		return score, reasons, nil
	}

	lowerContent := strings.ToLower(string(data))
	matchedKeywords := 0
	extraHits := 0
	for _, kw := range keywords {
		count := strings.Count(lowerContent, kw)
		if count == 0 {
			continue
		}
		matchedKeywords++
		if count > 1 {
			extraHits += min(count-1, 4)
		}
	}

	if matchedKeywords > 0 {
		score += matchedKeywords*3 + extraHits
		reasons = append(reasons, "content lexical match")
	}

	return score, reasons, data
}

func extractPathHints(text string) []string {
	matches := pathHintRegex.FindAllString(text, -1)
	hints := []string{}
	for _, m := range matches {
		cleaned := strings.Trim(m, ".,:;()[]{}\"'`")
		if strings.HasPrefix(cleaned, "http") || strings.Contains(cleaned, "@") {
			continue
		}
		if !slices.Contains(hints, cleaned) {
			hints = append(hints, cleaned)
		}
	}
	slices.Sort(hints)
	return hints
}

func extractKeywords(text string) []string {
	seen := map[string]bool{}
	keywords := []string{}

	add := func(tok string) {
		tok = strings.ToLower(strings.TrimSpace(tok))
		if len(tok) < 3 || stopwords[tok] || seen[tok] {
			return
		}
		seen[tok] = true
		keywords = append(keywords, tok)
	}

	// Split on non-alphanumeric separators first, then also split camelCase identifiers.
	rawTokens := strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for _, raw := range rawTokens {
		add(raw)
		for _, part := range splitCamelCase(raw) {
			add(part)
		}
	}

	slices.Sort(keywords)
	if len(keywords) > 24 {
		keywords = keywords[:24]
	}
	return keywords
}

func splitCamelCase(s string) []string {
	runes := []rune(s)
	if len(runes) < 3 {
		return nil
	}
	parts := []string{}
	start := 0
	for i := 1; i < len(runes); i++ {
		if unicode.IsUpper(runes[i]) && unicode.IsLower(runes[i-1]) {
			parts = append(parts, string(runes[start:i]))
			start = i
		}
	}
	if start > 0 {
		parts = append(parts, string(runes[start:]))
	}
	return parts
}

func shouldSkipFile(relPath string) bool {
	ext := strings.ToLower(filepath.Ext(relPath))
	if ignoredExts[ext] {
		return true
	}
	base := filepath.Base(relPath)
	return base == "package-lock.json" || base == "pnpm-lock.yaml" || base == "yarn.lock"
}

func isBinary(data []byte) bool {
	checkLen := min(len(data), 1024)
	return bytes.IndexByte(data[:checkLen], 0) >= 0
}
