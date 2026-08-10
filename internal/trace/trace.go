// Package trace parses newline-delimited JSON (JSONL) traces of LLM API calls.
//
// Each line is a self-contained JSON object describing a single request. Lines
// that are blank are ignored; lines that fail to parse or that are missing
// required fields are skipped (with a warning) and counted, so a few corrupt
// records never abort a whole run.
package trace

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"time"
)

// Record is a validated trace entry.
type Record struct {
	Provider     string
	Model        string
	InputTokens  int
	OutputTokens int
	Timestamp    time.Time
	// DurationMs is the request latency in milliseconds. It is only meaningful
	// when HasDuration is true.
	DurationMs  float64
	HasDuration bool
}

// rawRecord mirrors the on-disk JSON. Pointers let us distinguish a missing
// field from a zero value.
type rawRecord struct {
	Provider     *string  `json:"provider"`
	Model        *string  `json:"model"`
	InputTokens  *int     `json:"input_tokens"`
	OutputTokens *int     `json:"output_tokens"`
	Timestamp    *string  `json:"timestamp"`
	DurationMs   *float64 `json:"duration_ms"`
}

// Result is the outcome of parsing a trace stream.
type Result struct {
	Records []Record
	// Malformed counts non-blank lines that could not be parsed into a Record.
	Malformed int
}

// maxLineBytes bounds a single JSONL line so a pathological file cannot exhaust
// memory. 8 MiB is far larger than any realistic trace record.
const maxLineBytes = 8 * 1024 * 1024

// Parse reads a JSONL trace from r. Malformed lines are skipped and counted;
// a human-readable warning is written to warn for each one. A non-nil error is
// returned only for an underlying I/O failure, never for bad data.
func Parse(r io.Reader, warn io.Writer) (Result, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), maxLineBytes)

	var res Result
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		rec, err := parseLine(line)
		if err != nil {
			res.Malformed++
			if warn != nil {
				fmt.Fprintf(warn, "warning: skipping malformed trace line %d: %v\n", lineNo, err)
			}
			continue
		}
		res.Records = append(res.Records, rec)
	}
	if err := sc.Err(); err != nil {
		return res, fmt.Errorf("reading trace: %w", err)
	}
	return res, nil
}

func parseLine(b []byte) (Record, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	var raw rawRecord
	if err := dec.Decode(&raw); err != nil {
		return Record{}, fmt.Errorf("invalid JSON: %w", err)
	}

	if raw.Provider == nil || *raw.Provider == "" {
		return Record{}, fmt.Errorf("missing or empty 'provider'")
	}
	if raw.Model == nil || *raw.Model == "" {
		return Record{}, fmt.Errorf("missing or empty 'model'")
	}
	if raw.InputTokens == nil {
		return Record{}, fmt.Errorf("missing 'input_tokens'")
	}
	if raw.OutputTokens == nil {
		return Record{}, fmt.Errorf("missing 'output_tokens'")
	}
	if *raw.InputTokens < 0 {
		return Record{}, fmt.Errorf("negative 'input_tokens': %d", *raw.InputTokens)
	}
	if *raw.OutputTokens < 0 {
		return Record{}, fmt.Errorf("negative 'output_tokens': %d", *raw.OutputTokens)
	}
	if raw.Timestamp == nil || *raw.Timestamp == "" {
		return Record{}, fmt.Errorf("missing 'timestamp'")
	}
	ts, err := time.Parse(time.RFC3339, *raw.Timestamp)
	if err != nil {
		return Record{}, fmt.Errorf("invalid RFC3339 'timestamp' %q", *raw.Timestamp)
	}

	rec := Record{
		Provider:     *raw.Provider,
		Model:        *raw.Model,
		InputTokens:  *raw.InputTokens,
		OutputTokens: *raw.OutputTokens,
		Timestamp:    ts,
	}
	// duration_ms is optional. A negative, NaN or infinite value is treated as
	// "not present" rather than corrupting the whole record, so cost accounting
	// still succeeds even when latency data is dirty.
	if raw.DurationMs != nil {
		d := *raw.DurationMs
		if d >= 0 && !math.IsNaN(d) && !math.IsInf(d, 0) {
			rec.DurationMs = d
			rec.HasDuration = true
		}
	}
	return rec, nil
}
