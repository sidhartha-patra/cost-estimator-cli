package main

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

// update regenerates the golden report file. Run:
//
//	go test ./... -run TestGoldenReport -update
//
// whenever the report format changes intentionally, then review the diff.
var update = flag.Bool("update", false, "update golden report file")

const goldenPath = "testdata/golden_report.txt"

func TestGoldenReport(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{
		"--trace", "testdata/trace.jsonl",
		"--pricing", "testdata/pricing.yaml",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run exited with code %d, stderr:\n%s", code, stderr.String())
	}

	if *update {
		if err := os.WriteFile(goldenPath, stdout.Bytes(), 0o644); err != nil {
			t.Fatalf("update golden: %v", err)
		}
		t.Logf("updated golden file %s", goldenPath)
	}

	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden (run with -update to create it): %v", err)
	}
	if got := stdout.String(); got != string(want) {
		t.Fatalf("report output does not match golden file %s.\n"+
			"Run 'go test ./... -run TestGoldenReport -update' to regenerate if the change is intended.\n"+
			"--- got ---\n%s\n--- want ---\n%s", goldenPath, got, string(want))
	}
}

func TestRunMissingPricingFile(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{
		"--trace", "testdata/trace.jsonl",
		"--pricing", filepath.Join(t.TempDir(), "missing.yaml"),
	}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("expected exit code 1, got %d", code)
	}
}

func TestRunMissingTraceFile(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{
		"--trace", filepath.Join(t.TempDir(), "missing.jsonl"),
		"--pricing", "testdata/pricing.yaml",
	}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("expected exit code 1, got %d", code)
	}
}

func TestRunVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"--version"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("version exit code = %d", code)
	}
	if stdout.Len() == 0 {
		t.Fatal("expected version output on stdout")
	}
}

func TestRunUnknownFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"--nope"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("expected exit code 2 for bad flag, got %d", code)
	}
}
