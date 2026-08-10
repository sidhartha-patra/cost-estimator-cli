package report

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/sidhartha-patra/cost-estimator-cli/internal/aggregate"
	"github.com/sidhartha-patra/cost-estimator-cli/internal/pricing"
	"github.com/sidhartha-patra/cost-estimator-cli/internal/trace"
)

func TestHumanInt(t *testing.T) {
	tests := []struct {
		in   int64
		want string
	}{
		{0, "0"},
		{5, "5"},
		{100, "100"},
		{1000, "1,000"},
		{16700, "16,700"},
		{1234567, "1,234,567"},
		{-2500, "-2,500"},
	}
	for _, tc := range tests {
		if got := humanInt(tc.in); got != tc.want {
			t.Fatalf("humanInt(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestMoneyAndMs(t *testing.T) {
	if got := money(0.0075); got != "$0.0075" {
		t.Fatalf("money = %q", got)
	}
	if got := money(0); got != "$0.0000" {
		t.Fatalf("money zero = %q", got)
	}
	if got := ms(1800); got != "1800" {
		t.Fatalf("ms integer = %q", got)
	}
	if got := ms(123.5); got != "123.5" {
		t.Fatalf("ms fractional = %q", got)
	}
}

func TestPad(t *testing.T) {
	if got := pad("ab", 5, alignLeft); got != "ab   " {
		t.Fatalf("pad left = %q", got)
	}
	if got := pad("ab", 5, alignRight); got != "   ab" {
		t.Fatalf("pad right = %q", got)
	}
	if got := pad("abcdef", 3, alignLeft); got != "abcdef" {
		t.Fatalf("pad overflow = %q", got)
	}
}

func TestRenderSmoke(t *testing.T) {
	table := pricing.Table{Models: map[string]pricing.PriceEntry{
		"p/a": {InputPricePer1K: 0.001, OutputPricePer1K: 0.002},
	}}
	records := []trace.Record{
		{Provider: "p", Model: "a", InputTokens: 1000, OutputTokens: 1000,
			Timestamp: mustTime(t, "2026-01-01T00:00:00Z"), DurationMs: 100, HasDuration: true},
	}
	r := aggregate.Build(records, table, nil)
	var buf bytes.Buffer
	Render(&buf, r)
	out := buf.String()
	for _, want := range []string{
		"LLM Cost & Usage Report",
		"Cost & Usage by Provider",
		"Cost & Usage by Model",
		"Daily Cost Trend (UTC)",
		"Latency by Model (ms)",
		"$0.0030",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("render output missing %q:\n%s", want, out)
		}
	}
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("bad time: %v", err)
	}
	return v
}
