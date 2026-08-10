// Command cost-estimator parses a JSONL trace of LLM API calls and prints a
// cost and usage report using a configurable pricing table.
//
// Usage:
//
//	cost-estimator --trace trace.jsonl --pricing pricing.yaml
//
// The tool operates purely on already-collected trace logs; it never contacts a
// provider API. Pricing is read from a local YAML or JSON file that you keep up
// to date.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/sidhartha-patra/cost-estimator-cli/internal/aggregate"
	"github.com/sidhartha-patra/cost-estimator-cli/internal/report"
	"github.com/sidhartha-patra/cost-estimator-cli/internal/trace"

	"github.com/sidhartha-patra/cost-estimator-cli/internal/pricing"
)

// version is reported by --version. Bump on release.
const version = "1.0.0"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is the testable entry point. It returns a process exit code: 0 on
// success, 1 on a runtime error, 2 on a usage/flag error.
func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("cost-estimator", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintf(stderr, "cost-estimator - LLM cost & usage report from a JSONL trace\n\n")
		fmt.Fprintf(stderr, "Usage:\n  cost-estimator --trace <path> --pricing <path>\n\n")
		fmt.Fprintf(stderr, "Flags:\n")
		fs.PrintDefaults()
	}

	tracePath := fs.String("trace", "trace.jsonl", "path to the JSONL trace file")
	pricingPath := fs.String("pricing", "pricing.yaml", "path to the pricing config (YAML or JSON)")
	showVersion := fs.Bool("version", false, "print version and exit")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *showVersion {
		fmt.Fprintf(stdout, "cost-estimator %s\n", version)
		return 0
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: unexpected arguments: %v\n", fs.Args())
		fs.Usage()
		return 2
	}

	table, err := pricing.Load(*pricingPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	f, err := os.Open(*tracePath)
	if err != nil {
		fmt.Fprintf(stderr, "error: opening trace: %v\n", err)
		return 1
	}
	defer f.Close()

	parsed, err := trace.Parse(f, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	rep := aggregate.Build(parsed.Records, table, stderr)
	rep.Malformed = parsed.Malformed

	report.Render(stdout, rep)
	return 0
}
