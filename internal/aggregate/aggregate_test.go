package aggregate

import (
	"bytes"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/sidhartha-patra/cost-estimator-cli/internal/pricing"
	"github.com/sidhartha-patra/cost-estimator-cli/internal/trace"
)

const eps = 1e-9

func ts(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("bad timestamp %q: %v", s, err)
	}
	return v
}

func rec(provider, model string, in, out int, tm time.Time, dur float64, hasDur bool) trace.Record {
	return trace.Record{
		Provider:     provider,
		Model:        model,
		InputTokens:  in,
		OutputTokens: out,
		Timestamp:    tm,
		DurationMs:   dur,
		HasDuration:  hasDur,
	}
}

func testTable() pricing.Table {
	return pricing.Table{Models: map[string]pricing.PriceEntry{
		"p/a": {InputPricePer1K: 0.001, OutputPricePer1K: 0.002},
		"p/b": {InputPricePer1K: 0.01, OutputPricePer1K: 0.02},
	}}
}

func TestBuildAggregation(t *testing.T) {
	records := []trace.Record{
		rec("p", "a", 1000, 1000, ts(t, "2026-01-01T01:00:00Z"), 100, true), // cost 0.003
		rec("p", "a", 2000, 0, ts(t, "2026-01-01T05:00:00Z"), 300, true),    // cost 0.002
		rec("p", "b", 1000, 1000, ts(t, "2026-01-02T01:00:00Z"), 200, true), // cost 0.03
		rec("q", "c", 5000, 5000, ts(t, "2026-01-02T02:00:00Z"), 500, true), // unpriced
	}

	var warn bytes.Buffer
	r := Build(records, testTable(), &warn)

	if r.TotalRequests != 4 {
		t.Fatalf("TotalRequests = %d, want 4", r.TotalRequests)
	}
	if r.TotalInput != 9000 || r.TotalOutput != 7000 {
		t.Fatalf("token totals wrong: in=%d out=%d", r.TotalInput, r.TotalOutput)
	}
	if math.Abs(r.TotalCost-0.035) > eps {
		t.Fatalf("TotalCost = %.10f, want 0.035", r.TotalCost)
	}
	if r.Unpriced != 1 {
		t.Fatalf("Unpriced = %d, want 1", r.Unpriced)
	}
	if !r.MinTime.Equal(ts(t, "2026-01-01T01:00:00Z")) || !r.MaxTime.Equal(ts(t, "2026-01-02T02:00:00Z")) {
		t.Fatalf("time range wrong: %v .. %v", r.MinTime, r.MaxTime)
	}
	if n := strings.Count(warn.String(), "no pricing entry for q/c"); n != 1 {
		t.Fatalf("expected exactly one unpriced warning, got %d:\n%s", n, warn.String())
	}

	// By provider.
	assertUsage(t, "provider p", r.ByProvider["p"], usageWant{req: 3, in: 4000, out: 2000, cost: 0.035, priced: true})
	assertUsage(t, "provider q", r.ByProvider["q"], usageWant{req: 1, in: 5000, out: 5000, cost: 0, priced: false})

	// By model.
	assertUsage(t, "model p/a", r.ByModel["p/a"], usageWant{req: 2, in: 3000, out: 1000, cost: 0.005, priced: true})
	assertUsage(t, "model p/b", r.ByModel["p/b"], usageWant{req: 1, in: 1000, out: 1000, cost: 0.03, priced: true})
	assertUsage(t, "model q/c", r.ByModel["q/c"], usageWant{req: 1, in: 5000, out: 5000, cost: 0, priced: false})

	// By day (UTC).
	assertUsage(t, "day 01-01", r.ByDay["2026-01-01"], usageWant{req: 2, in: 3000, out: 1000, cost: 0.005, priced: true})
	assertUsage(t, "day 01-02", r.ByDay["2026-01-02"], usageWant{req: 2, in: 6000, out: 6000, cost: 0.03, priced: false})

	// Latency for provider p: sorted [100,200,300].
	lp := r.ByProvider["p"].Latency()
	if lp.Samples != 3 || lp.P50 != 200 || lp.P95 != 300 || lp.P99 != 300 {
		t.Fatalf("provider p latency wrong: %+v", lp)
	}
}

type usageWant struct {
	req     int
	in, out int64
	cost    float64
	priced  bool
}

func assertUsage(t *testing.T, name string, u *Usage, w usageWant) {
	t.Helper()
	if u == nil {
		t.Fatalf("%s: usage is nil", name)
	}
	if u.Requests != w.req {
		t.Fatalf("%s: Requests = %d, want %d", name, u.Requests, w.req)
	}
	if u.InputTokens != w.in || u.OutputTokens != w.out {
		t.Fatalf("%s: tokens in=%d out=%d, want in=%d out=%d", name, u.InputTokens, u.OutputTokens, w.in, w.out)
	}
	if math.Abs(u.Cost-w.cost) > eps {
		t.Fatalf("%s: Cost = %.10f, want %.10f", name, u.Cost, w.cost)
	}
	if u.Priced != w.priced {
		t.Fatalf("%s: Priced = %v, want %v", name, u.Priced, w.priced)
	}
}

func TestBuildDayUsesUTC(t *testing.T) {
	// 00:30 at +02:00 is 22:30 the previous day in UTC.
	records := []trace.Record{
		rec("p", "a", 1000, 0, ts(t, "2026-03-10T00:30:00+02:00"), 0, false),
	}
	r := Build(records, testTable(), nil)
	if _, ok := r.ByDay["2026-03-09"]; !ok {
		t.Fatalf("expected day bucket 2026-03-09 (UTC), got keys %v", SortedKeys(r.ByDay))
	}
}

func TestPercentileNearestRank(t *testing.T) {
	ten := []float64{10, 20, 30, 40, 50, 60, 70, 80, 90, 100}
	tests := []struct {
		p    float64
		want float64
	}{
		{0, 10},    // p<=0 clamps to first
		{50, 50},   // rank ceil(5)=5 -> index 4
		{90, 90},   // rank ceil(9)=9 -> index 8
		{95, 100},  // rank ceil(9.5)=10 -> index 9
		{99, 100},  // rank ceil(9.9)=10 -> index 9
		{100, 100}, // p>=100 clamps to last
	}
	for _, tc := range tests {
		if got := Percentile(ten, tc.p); got != tc.want {
			t.Fatalf("Percentile(p=%v) = %v, want %v", tc.p, got, tc.want)
		}
	}

	four := []float64{10, 20, 30, 40}
	if got := Percentile(four, 25); got != 10 { // ceil(1)=1
		t.Fatalf("p25 of four = %v, want 10", got)
	}
	if got := Percentile(four, 50); got != 20 { // ceil(2)=2
		t.Fatalf("p50 of four = %v, want 20", got)
	}
	if got := Percentile(four, 75); got != 30 { // ceil(3)=3
		t.Fatalf("p75 of four = %v, want 30", got)
	}

	if got := Percentile([]float64{42}, 99); got != 42 {
		t.Fatalf("single-element percentile = %v, want 42", got)
	}
	if got := Percentile(nil, 50); got != 0 {
		t.Fatalf("empty percentile = %v, want 0", got)
	}
}

func TestUsageLatencyEmpty(t *testing.T) {
	u := &Usage{}
	if u.HasLatency() {
		t.Fatal("empty usage should have no latency")
	}
	if l := u.Latency(); l.Samples != 0 || l.P50 != 0 {
		t.Fatalf("empty latency stats = %+v", l)
	}
}
