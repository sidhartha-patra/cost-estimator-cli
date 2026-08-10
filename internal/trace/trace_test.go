package trace

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestParseValidAndMalformed(t *testing.T) {
	input := strings.Join([]string{
		`{"provider":"openai","model":"gpt-4o","input_tokens":1000,"output_tokens":500,"timestamp":"2026-01-01T10:00:00Z","duration_ms":1200}`,
		``, // blank line -> ignored, not malformed
		`{"provider":"anthropic","model":"claude-3-5-sonnet","input_tokens":1500,"output_tokens":800,"timestamp":"2026-01-01T23:59:00Z"}`,                       // no duration
		`{"provider":"openai","model":"gpt-4o","input_tokens":200,"output_tokens":100,"timestamp":"2026-01-03T15:00:00Z","duration_ms":700,"request_id":"abc"}`, // extra field ignored
		`{ not valid json`, // malformed: bad json
		`{"provider":"openai","model":"gpt-4o","input_tokens":100,"timestamp":"2026-01-03T16:00:00Z"}`,                  // malformed: missing output_tokens
		`{"provider":"","model":"gpt-4o","input_tokens":1,"output_tokens":1,"timestamp":"2026-01-01T00:00:00Z"}`,        // malformed: empty provider
		`{"provider":"openai","model":"gpt-4o","input_tokens":-5,"output_tokens":1,"timestamp":"2026-01-01T00:00:00Z"}`, // malformed: negative tokens
		`{"provider":"openai","model":"gpt-4o","input_tokens":1,"output_tokens":1,"timestamp":"not-a-time"}`,            // malformed: bad timestamp
	}, "\n")

	var warn bytes.Buffer
	res, err := Parse(strings.NewReader(input), &warn)
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}

	if len(res.Records) != 3 {
		t.Fatalf("got %d records, want 3", len(res.Records))
	}
	if res.Malformed != 5 {
		t.Fatalf("got %d malformed, want 5", res.Malformed)
	}
	// One warning per malformed line.
	if n := strings.Count(warn.String(), "warning:"); n != 5 {
		t.Fatalf("got %d warnings, want 5:\n%s", n, warn.String())
	}

	first := res.Records[0]
	if first.Provider != "openai" || first.Model != "gpt-4o" {
		t.Fatalf("unexpected first record identity: %+v", first)
	}
	if first.InputTokens != 1000 || first.OutputTokens != 500 {
		t.Fatalf("unexpected first record tokens: %+v", first)
	}
	if !first.HasDuration || first.DurationMs != 1200 {
		t.Fatalf("unexpected first record duration: %+v", first)
	}
	wantTS := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	if !first.Timestamp.Equal(wantTS) {
		t.Fatalf("unexpected timestamp: %v", first.Timestamp)
	}

	// Second record has no duration.
	if res.Records[1].HasDuration {
		t.Fatalf("record 2 should have no duration: %+v", res.Records[1])
	}
}

func TestParseDurationEdgeCases(t *testing.T) {
	base := `{"provider":"p","model":"m","input_tokens":1,"output_tokens":1,"timestamp":"2026-01-01T00:00:00Z"`
	tests := []struct {
		name        string
		durationTok string
		wantHas     bool
		wantVal     float64
	}{
		{"positive", `,"duration_ms":123.5}`, true, 123.5},
		{"zero", `,"duration_ms":0}`, true, 0},
		{"negative_ignored", `,"duration_ms":-1}`, false, 0},
		{"absent", `}`, false, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var warn bytes.Buffer
			res, err := Parse(strings.NewReader(base+tc.durationTok), &warn)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if len(res.Records) != 1 {
				t.Fatalf("want 1 record, got %d (malformed=%d)", len(res.Records), res.Malformed)
			}
			r := res.Records[0]
			if r.HasDuration != tc.wantHas || (tc.wantHas && r.DurationMs != tc.wantVal) {
				t.Fatalf("duration handling wrong: %+v", r)
			}
		})
	}
}

func TestParseNilWarnDoesNotPanic(t *testing.T) {
	res, err := Parse(strings.NewReader("garbage\n"), nil)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if res.Malformed != 1 {
		t.Fatalf("want 1 malformed, got %d", res.Malformed)
	}
}

func TestParseEmptyInput(t *testing.T) {
	res, err := Parse(strings.NewReader("\n\n   \n"), nil)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(res.Records) != 0 || res.Malformed != 0 {
		t.Fatalf("expected no records and no malformed, got %+v", res)
	}
}
