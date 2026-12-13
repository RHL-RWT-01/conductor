package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/repo"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "repo":
		runRepoCommand(os.Args[2:])
	case "task":
		runTaskCommand(os.Args[2:])
	case "workflow":
		runWorkflowCommand(os.Args[2:])
	case "metrics":
		cmdMetrics(os.Args[2:])
	case "eval":
		cmdEval(os.Args[2:])
	case "-h", "--help", "help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
		printUsage()
		os.Exit(2)
	}
}

func runRepoCommand(args []string) {
	if len(args) < 1 {
		printUsage()
		os.Exit(2)
	}

	switch args[0] {
	case "onboard":
		cmdRepoOnboard(args[1:])
	case "list":
		cmdRepoList(args[1:])
	case "inspect":
		cmdRepoInspect(args[1:])
	case "baseline":
		cmdRepoBaseline(args[1:])
	case "detect":
		cmdRepoDetect(args[1:])
	case "policy":
		cmdRepoPolicy(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown repo subcommand %q\n\n", args[0])
		printUsage()
		os.Exit(2)
	}
}

func runTaskCommand(args []string) {
	if len(args) < 1 {
		printUsage()
		os.Exit(2)
	}

	switch args[0] {
	case "create":
		cmdTaskCreate(args[1:])
	case "list":
		cmdTaskList(args[1:])
	case "inspect":
		cmdTaskInspect(args[1:])
	case "plan":
		cmdTaskPlan(args[1:])
	case "runs":
		cmdTaskRuns(args[1:])
	case "review":
		cmdTaskReview(args[1:])
	case "pr":
		cmdTaskPR(args[1:])
	case "approve":
		cmdTaskDecision(args[1:], true)
	case "reject":
		cmdTaskDecision(args[1:], false)
	case "context":
		cmdTaskContext(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown task subcommand %q\n\n", args[0])
		printUsage()
		os.Exit(2)
	}
}

func runWorkflowCommand(args []string) {
	if len(args) < 1 {
		printUsage()
		os.Exit(2)
	}

	switch args[0] {
	case "list":
		cmdWorkflowList(args[1:])
	case "inspect":
		cmdWorkflowInspect(args[1:])
	case "cancel":
		cmdWorkflowCancel(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown workflow subcommand %q\n\n", args[0])
		printUsage()
		os.Exit(2)
	}
}

func cmdRepoOnboard(args []string) {
	fs := flag.NewFlagSet("repo onboard", flag.ExitOnError)
	apiBase := fs.String("api", defaultAPI(), "Factory API base URL")
	skipBaseline := fs.Bool("skip-baseline", false, "Skip Docker baseline verification")
	_ = fs.Parse(args)

	if fs.NArg() < 1 {
		fatalf("usage: factory repo onboard <owner/name> [--skip-baseline]")
	}

	payload := map[string]any{
		"repo":          fs.Arg(0),
		"skip_baseline": *skipBaseline,
	}
	raw, err := apiRequest(http.MethodPost, strings.TrimRight(*apiBase, "/")+"/api/v1/repos/onboard", payload)
	if err != nil {
		fatalf("%v", err)
	}
	printPrettyJSON(raw)
}

func cmdRepoList(args []string) {
	fs := flag.NewFlagSet("repo list", flag.ExitOnError)
	apiBase := fs.String("api", defaultAPI(), "Factory API base URL")
	_ = fs.Parse(args)

	raw, err := apiRequest(http.MethodGet, strings.TrimRight(*apiBase, "/")+"/api/v1/repos", nil)
	if err != nil {
		fatalf("%v", err)
	}
	printPrettyJSON(raw)
}

func cmdRepoInspect(args []string) {
	fs := flag.NewFlagSet("repo inspect", flag.ExitOnError)
	apiBase := fs.String("api", defaultAPI(), "Factory API base URL")
	_ = fs.Parse(args)

	if fs.NArg() < 1 {
		fatalf("usage: factory repo inspect <repo-id-or-owner/name>")
	}

	target := fs.Arg(0)
	base := strings.TrimRight(*apiBase, "/")
	endpoint := base + "/api/v1/repos/" + url.PathEscape(target)
	if strings.Contains(target, "/") {
		endpoint = base + "/api/v1/repos/by-slug?slug=" + url.QueryEscape(target)
	}

	raw, err := apiRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		fatalf("%v", err)
	}
	printPrettyJSON(raw)
}

func cmdRepoBaseline(args []string) {
	fs := flag.NewFlagSet("repo baseline", flag.ExitOnError)
	apiBase := fs.String("api", defaultAPI(), "Factory API base URL")
	_ = fs.Parse(args)

	if fs.NArg() < 1 {
		fatalf("usage: factory repo baseline <repo-id>")
	}
	endpoint := strings.TrimRight(*apiBase, "/") + "/api/v1/repos/" + url.PathEscape(fs.Arg(0)) + "/baseline"
	raw, err := apiRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		fatalf("%v", err)
	}
	printPrettyJSON(raw)
}

func cmdRepoDetect(args []string) {
	fs := flag.NewFlagSet("repo detect", flag.ExitOnError)
	_ = fs.Parse(args)

	targetDir := "."
	if fs.NArg() >= 1 {
		targetDir = fs.Arg(0)
	}

	profile, err := repo.DetectProfile(context.Background(), targetDir, repo.DetectOptions{})
	if err != nil {
		fatalf("detecting repository profile: %v", err)
	}
	encoded, err := json.MarshalIndent(profile, "", "  ")
	if err != nil {
		fatalf("encoding profile: %v", err)
	}
	fmt.Println(string(encoded))
}

func cmdRepoPolicy(args []string) {
	fs := flag.NewFlagSet("repo policy", flag.ExitOnError)
	apiBase := fs.String("api", defaultAPI(), "Factory API base URL")
	maxConcurrent := fs.Int("max-concurrent", 1, "Max concurrent tasks for this repository")
	maxRepairs := fs.Int("max-repairs", 2, "Default max repair attempts for tasks")
	_ = fs.Parse(args)

	if fs.NArg() < 1 {
		fatalf("usage: factory repo policy --max-concurrent N --max-repairs M <repo-id>")
	}
	endpoint := strings.TrimRight(*apiBase, "/") + "/api/v1/repos/" + url.PathEscape(fs.Arg(0)) + "/policy"
	raw, err := apiRequest(http.MethodPatch, endpoint, map[string]int{
		"max_concurrent_tasks": *maxConcurrent,
		"default_max_repairs":  *maxRepairs,
	})
	if err != nil {
		fatalf("%v", err)
	}
	printPrettyJSON(raw)
}

func cmdMetrics(args []string) {
	fs := flag.NewFlagSet("metrics", flag.ExitOnError)
	apiBase := fs.String("api", defaultAPI(), "Factory API base URL")
	_ = fs.Parse(args)

	raw, err := apiRequest(http.MethodGet, strings.TrimRight(*apiBase, "/")+"/api/v1/metrics", nil)
	if err != nil {
		fatalf("%v", err)
	}
	printPrettyJSON(raw)
}

func cmdTaskCreate(args []string) {
	fs := flag.NewFlagSet("task create", flag.ExitOnError)
	apiBase := fs.String("api", defaultAPI(), "Factory API base URL")
	repoSlug := fs.String("repo", "", "Repository slug (owner/name)")
	repoID := fs.String("repo-id", "", "Repository ID")
	issueNum := fs.Int("issue", 0, "GitHub issue number")
	title := fs.String("title", "", "Task title (required if --issue is omitted)")
	desc := fs.String("desc", "", "Task description")
	_ = fs.Parse(args)

	if *repoSlug == "" && *repoID == "" {
		fatalf("usage: factory task create --repo <owner/name> [--issue N | --title \"...\" --desc \"...\"]")
	}

	payload := map[string]any{
		"repo":          *repoSlug,
		"repository_id": *repoID,
		"issue_number":  *issueNum,
		"title":         *title,
		"description":   *desc,
	}
	raw, err := apiRequest(http.MethodPost, strings.TrimRight(*apiBase, "/")+"/api/v1/tasks", payload)
	if err != nil {
		fatalf("%v", err)
	}
	printPrettyJSON(raw)
}

func cmdTaskList(args []string) {
	fs := flag.NewFlagSet("task list", flag.ExitOnError)
	apiBase := fs.String("api", defaultAPI(), "Factory API base URL")
	repoID := fs.String("repo-id", "", "Filter by repository ID")
	status := fs.String("status", "", "Filter by task status")
	_ = fs.Parse(args)

	q := url.Values{}
	if *repoID != "" {
		q.Set("repository_id", *repoID)
	}
	if *status != "" {
		q.Set("status", *status)
	}
	endpoint := strings.TrimRight(*apiBase, "/") + "/api/v1/tasks"
	if encoded := q.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	raw, err := apiRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		fatalf("%v", err)
	}
	printPrettyJSON(raw)
}

func cmdTaskInspect(args []string) {
	fs := flag.NewFlagSet("task inspect", flag.ExitOnError)
	apiBase := fs.String("api", defaultAPI(), "Factory API base URL")
	_ = fs.Parse(args)

	if fs.NArg() < 1 {
		fatalf("usage: factory task inspect <task-id>")
	}
	endpoint := strings.TrimRight(*apiBase, "/") + "/api/v1/tasks/" + url.PathEscape(fs.Arg(0))
	raw, err := apiRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		fatalf("%v", err)
	}
	printPrettyJSON(raw)
}

func cmdTaskPlan(args []string) {
	fs := flag.NewFlagSet("task plan", flag.ExitOnError)
	apiBase := fs.String("api", defaultAPI(), "Factory API base URL")
	_ = fs.Parse(args)

	if fs.NArg() < 1 {
		fatalf("usage: factory task plan <task-id>")
	}
	endpoint := strings.TrimRight(*apiBase, "/") + "/api/v1/tasks/" + url.PathEscape(fs.Arg(0)) + "/plan"
	raw, err := apiRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		fatalf("%v", err)
	}
	printPrettyJSON(raw)
}

func cmdTaskRuns(args []string) {
	fs := flag.NewFlagSet("task runs", flag.ExitOnError)
	apiBase := fs.String("api", defaultAPI(), "Factory API base URL")
	_ = fs.Parse(args)

	if fs.NArg() < 1 {
		fatalf("usage: factory task runs <task-id>")
	}
	endpoint := strings.TrimRight(*apiBase, "/") + "/api/v1/tasks/" + url.PathEscape(fs.Arg(0)) + "/runs"
	raw, err := apiRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		fatalf("%v", err)
	}
	printPrettyJSON(raw)
}

func cmdTaskReview(args []string) {
	fs := flag.NewFlagSet("task review", flag.ExitOnError)
	apiBase := fs.String("api", defaultAPI(), "Factory API base URL")
	_ = fs.Parse(args)

	if fs.NArg() < 1 {
		fatalf("usage: factory task review <task-id>")
	}
	endpoint := strings.TrimRight(*apiBase, "/") + "/api/v1/tasks/" + url.PathEscape(fs.Arg(0)) + "/review"
	raw, err := apiRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		fatalf("%v", err)
	}
	printPrettyJSON(raw)
}

func cmdTaskPR(args []string) {
	fs := flag.NewFlagSet("task pr", flag.ExitOnError)
	apiBase := fs.String("api", defaultAPI(), "Factory API base URL")
	_ = fs.Parse(args)

	if fs.NArg() < 1 {
		fatalf("usage: factory task pr <task-id>")
	}
	endpoint := strings.TrimRight(*apiBase, "/") + "/api/v1/tasks/" + url.PathEscape(fs.Arg(0)) + "/pr"
	raw, err := apiRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		fatalf("%v", err)
	}
	printPrettyJSON(raw)
}

func cmdTaskDecision(args []string, approved bool) {
	verb := "reject"
	if approved {
		verb = "approve"
	}
	fs := flag.NewFlagSet("task "+verb, flag.ExitOnError)
	apiBase := fs.String("api", defaultAPI(), "Factory API base URL")
	reviewer := fs.String("reviewer", os.Getenv("USER"), "Reviewer identifier")
	comment := fs.String("comment", "", "Optional review note")
	_ = fs.Parse(args)

	if fs.NArg() < 1 {
		fatalf("usage: factory task %s <task-id> [--reviewer NAME] [--comment \"...\"]", verb)
	}
	endpoint := strings.TrimRight(*apiBase, "/") + "/api/v1/tasks/" + url.PathEscape(fs.Arg(0)) + "/" + verb
	raw, err := apiRequest(http.MethodPost, endpoint, map[string]string{
		"reviewer": *reviewer,
		"comment":  *comment,
	})
	if err != nil {
		fatalf("%v", err)
	}
	printPrettyJSON(raw)
}

func cmdTaskContext(args []string) {
	fs := flag.NewFlagSet("task context", flag.ExitOnError)
	dirFlag := fs.String("dir", "", "Target local repository directory (default current directory)")
	title := fs.String("title", "", "Issue or task title")
	desc := fs.String("desc", "", "Issue or task description")
	_ = fs.Parse(args)

	if strings.TrimSpace(*title) == "" {
		fatalf("usage: factory task context --title \"...\" [--desc \"...\"] [--dir PATH | PATH]")
	}
	targetDir := "."
	if *dirFlag != "" {
		targetDir = *dirFlag
	} else if fs.NArg() >= 1 {
		targetDir = fs.Arg(0)
	}

	rc, err := repo.GatherContext(context.Background(), targetDir, repo.ContextOptions{
		Title:       *title,
		Description: *desc,
	})
	if err != nil {
		fatalf("gathering context: %v", err)
	}
	encoded, err := json.MarshalIndent(rc, "", "  ")
	if err != nil {
		fatalf("encoding context: %v", err)
	}
	fmt.Println(string(encoded))
}

func cmdWorkflowList(args []string) {
	fs := flag.NewFlagSet("workflow list", flag.ExitOnError)
	apiBase := fs.String("api", defaultAPI(), "Factory API base URL")
	_ = fs.Parse(args)

	raw, err := apiRequest(http.MethodGet, strings.TrimRight(*apiBase, "/")+"/api/v1/workflows", nil)
	if err != nil {
		fatalf("%v", err)
	}
	printPrettyJSON(raw)
}

func cmdWorkflowInspect(args []string) {
	fs := flag.NewFlagSet("workflow inspect", flag.ExitOnError)
	apiBase := fs.String("api", defaultAPI(), "Factory API base URL")
	_ = fs.Parse(args)

	if fs.NArg() < 1 {
		fatalf("usage: factory workflow inspect <workflow-run-id>")
	}
	endpoint := strings.TrimRight(*apiBase, "/") + "/api/v1/workflows/" + url.PathEscape(fs.Arg(0))
	raw, err := apiRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		fatalf("%v", err)
	}
	printPrettyJSON(raw)
}

func cmdWorkflowCancel(args []string) {
	fs := flag.NewFlagSet("workflow cancel", flag.ExitOnError)
	apiBase := fs.String("api", defaultAPI(), "Factory API base URL")
	_ = fs.Parse(args)

	if fs.NArg() < 1 {
		fatalf("usage: factory workflow cancel <workflow-run-id>")
	}
	endpoint := strings.TrimRight(*apiBase, "/") + "/api/v1/workflows/" + url.PathEscape(fs.Arg(0)) + "/cancel"
	raw, err := apiRequest(http.MethodPost, endpoint, nil)
	if err != nil {
		fatalf("%v", err)
	}
	printPrettyJSON(raw)
}

func apiRequest(method, endpoint string, body any) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(data)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if authToken := strings.TrimSpace(os.Getenv("FACTORY_API_AUTH_TOKEN")); authToken != "" {
		req.Header.Set("Authorization", "Bearer "+authToken)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("API %s %s failed (%d): %s", method, endpoint, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return raw, nil
}

func printPrettyJSON(raw []byte) {
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		fmt.Println(string(raw))
		return
	}
	fmt.Println(out.String())
}

func defaultAPI() string {
	if v := os.Getenv("FACTORY_API_URL"); v != "" {
		return v
	}
	return "http://localhost:8080"
}

func printUsage() {
	fmt.Print(`Engineering Factory CLI

Usage:
  factory repo onboard <owner/name> [--skip-baseline] [--api URL]
  factory repo list [--api URL]
  factory repo inspect <repo-id-or-owner/name> [--api URL]
  factory repo baseline <repo-id> [--api URL]
  factory repo policy --max-concurrent N --max-repairs M <repo-id> [--api URL]
  factory repo detect [local-path]

  factory task create --repo <owner/name> [--issue N | --title "..." --desc "..."] [--api URL]
  factory task list [--repo-id ID] [--status STATUS] [--api URL]
  factory task inspect <task-id> [--api URL]
  factory task plan <task-id> [--api URL]
  factory task runs <task-id> [--api URL]
  factory task review <task-id> [--api URL]
  factory task pr <task-id> [--api URL]
  factory task approve <task-id> [--reviewer NAME] [--comment "..."] [--api URL]
  factory task reject <task-id> [--reviewer NAME] [--comment "..."] [--api URL]
  factory task context --title "..." [--desc "..."] [--dir PATH | PATH]

  factory workflow list [--api URL]
  factory workflow inspect <workflow-run-id> [--api URL]
  factory workflow cancel <workflow-run-id> [--api URL]

  factory metrics [--api URL]
`)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "error: "+format+"\n", args...)
	os.Exit(1)
}
