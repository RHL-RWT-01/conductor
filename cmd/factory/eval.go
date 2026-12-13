package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/rahul-rawat/engineering-factory/internal/agent"
	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/eval"
)

func cmdEval(args []string) {
	fs := flag.NewFlagSet("eval", flag.ExitOnError)
	suitePath := fs.String("suite", "", "Path to YAML or JSON eval suite file (required)")
	harnessesCSV := fs.String("harnesses", "claude-cli", "Comma-separated harnesses to compare (e.g. claude-cli,codex-cli,gemini-cli,agy-cli,custom-cli,stub)")
	outPath := fs.String("out", "", "Optional path to write full JSON benchmark report")
	_ = fs.Parse(args)

	if strings.TrimSpace(*suitePath) == "" {
		fmt.Fprintln(os.Stderr, "usage: factory eval --suite <eval.yaml> [--harnesses claude-cli,codex-cli] [--out report.json]")
		os.Exit(2)
	}

	suite, err := eval.LoadSuite(*suitePath)
	if err != nil {
		evalFatal(err)
	}

	available := map[string]contracts.Agent{
		"stub": agent.NewStubAgent(nil),
	}
	if bin := agent.FindClaudeBinary(); bin != "" {
		if ag, err := agent.NewLocalClaudeCodeAgent(nil, agent.WithLocalClaudeBinary(bin)); err == nil {
			available["claude-cli"] = ag
		}
	}
	if bin := agent.FindCLIBinary("CODEX_BIN", "codex"); bin != "" {
		if ag, err := agent.NewCodexLocalAgent(bin, os.Getenv("CODEX_MODEL"), nil); err == nil {
			available["codex-cli"] = ag
		}
	}
	if bin := agent.FindCLIBinary("GEMINI_BIN", "gemini"); bin != "" {
		if ag, err := agent.NewGeminiLocalAgent(bin, os.Getenv("GEMINI_MODEL"), nil); err == nil {
			available["gemini-cli"] = ag
		}
	}
	if bin := agent.FindCLIBinary("AGY_BIN", "agy"); bin != "" {
		if ag, err := agent.NewAntigravityLocalAgent(bin, os.Getenv("AGY_MODEL"), nil); err == nil {
			available["agy-cli"] = ag
		}
	}
	if customCmd := strings.TrimSpace(os.Getenv("FACTORY_CUSTOM_HARNESS_CMD")); customCmd != "" {
		if ag, err := agent.NewCustomCommandAgent(customCmd, "custom-cli", nil); err == nil {
			available["custom-cli"] = ag
		}
	}

	var requested []string
	for _, raw := range strings.Split(*harnessesCSV, ",") {
		if h := strings.ToLower(strings.TrimSpace(raw)); h != "" {
			requested = append(requested, h)
		}
	}

	runner := &eval.Runner{
		Harnesses: available,
		OnEvent: func(line string) {
			fmt.Println(line)
		},
	}

	report, err := runner.Run(context.Background(), suite, requested)
	if err != nil {
		evalFatal(err)
	}

	fmt.Printf("\n=== Benchmark Summary: %s ===\n", report.SuiteName)
	fmt.Printf("%-14s %-10s %-10s %-12s %-10s\n", "HARNESS", "PASSED", "PASS RATE", "AVG TIME", "COST USD")
	for _, s := range report.Summaries {
		fmt.Printf("%-14s %-10s %-9.1f%% %-12s $%.4f\n",
			s.Harness,
			fmt.Sprintf("%d/%d", s.PassedCases, s.TotalCases),
			s.PassRate*100,
			fmt.Sprintf("%dms", s.AvgDurationMS),
			s.TotalCostUSD,
		)
	}

	if strings.TrimSpace(*outPath) != "" {
		encoded, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			evalFatal(err)
		}
		if err := os.WriteFile(*outPath, encoded, 0o644); err != nil {
			evalFatal(err)
		}
		fmt.Printf("\nWrote detailed benchmark report to %s\n", *outPath)
	}
}

func evalFatal(err error) {
	fmt.Fprintf(os.Stderr, "error: %v\n", err)
	os.Exit(1)
}
