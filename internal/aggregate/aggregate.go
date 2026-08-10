// Package aggregate rolls up parsed trace records into cost and usage totals,
// grouped by provider, by model and by calendar day (UTC), and computes latency
// percentiles where duration data is available.
package aggregate

import (
	"io"
	"math"
	"sort"
	"time"

	"github.com/sidhartha-patra/cost-estimator-cli/internal/pricing"
	"github.com/sidhartha-patra/cost-estimator-cli/internal/trace"
)

// dayLayout is the UTC calendar-day key used for the daily trend.
const dayLayout = "2006-01-02"

// Usage is an accumulator for one group (a provider, a model or a day).
type Usage struct {
	Requests     int
	InputTokens  int64
	OutputTokens int64
	Cost         float64
	// Priced is false if at least one record in this group had no pricing entry.
	Priced    bool
	latencies []float64
}

func (u *Usage) add(rec trace.Record, cost float64, priced bool) {
	u.Requests++
	u.InputTokens += int64(rec.InputTokens)
	u.OutputTokens += int64(rec.OutputTokens)
	u.Cost += cost
	if !priced {
		u.Priced = false
	}
	if rec.HasDuration {
		u.latencies = append(u.latencies, rec.DurationMs)
	}
}

// LatencyStats summarises the latency distribution of a group.
type LatencyStats struct {
	Samples int
	P50     float64
	P95     float64
	P99     float64
}

// HasLatency reports whether the group has any duration samples.
func (u *Usage) HasLatency() bool { return len(u.latencies) > 0 }

// Latency returns the p50/p95/p99 latency (in ms) for the group using the
// nearest-rank method. It returns a zero-value LatencyStats when there are no
// samples.
func (u *Usage) Latency() LatencyStats {
	if len(u.latencies) == 0 {
		return LatencyStats{}
	}
	sorted := make([]float64, len(u.latencies))
	copy(sorted, u.latencies)
	sort.Float64s(sorted)
	return LatencyStats{
		Samples: len(sorted),
		P50:     Percentile(sorted, 50),
		P95:     Percentile(sorted, 95),
		P99:     Percentile(sorted, 99),
	}
}

// Percentile returns the p-th percentile (0..100) of an already-sorted slice
// using the nearest-rank method: rank = ceil(p/100 * N), value = sorted[rank-1].
// It panics on an unsorted slice only in the sense that results are undefined;
// callers must pass sorted input.
func Percentile(sorted []float64, p float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if p <= 0 {
		return sorted[0]
	}
	if p >= 100 {
		return sorted[n-1]
	}
	rank := int(math.Ceil(p / 100 * float64(n)))
	if rank < 1 {
		rank = 1
	}
	if rank > n {
		rank = n
	}
	return sorted[rank-1]
}

// Report is the fully aggregated view of a trace.
type Report struct {
	TotalRequests int
	Malformed     int
	// Unpriced counts records whose provider/model was absent from the pricing
	// table (their token usage is still aggregated; their cost is zero).
	Unpriced     int
	TotalInput   int64
	TotalOutput  int64
	TotalCost    float64
	MinTime      time.Time
	MaxTime      time.Time
	HasTimeRange bool

	ByProvider map[string]*Usage
	ByModel    map[string]*Usage
	ByDay      map[string]*Usage
}

// Build aggregates records against a pricing table. For every record whose
// provider/model is missing from the table, a single warning per unique key is
// written to warn (which may be nil).
func Build(records []trace.Record, table pricing.Table, warn io.Writer) *Report {
	r := &Report{
		Malformed:  0,
		ByProvider: map[string]*Usage{},
		ByModel:    map[string]*Usage{},
		ByDay:      map[string]*Usage{},
	}
	warnedMissing := map[string]bool{}

	for _, rec := range records {
		r.TotalRequests++
		r.TotalInput += int64(rec.InputTokens)
		r.TotalOutput += int64(rec.OutputTokens)

		if !r.HasTimeRange {
			r.MinTime, r.MaxTime = rec.Timestamp, rec.Timestamp
			r.HasTimeRange = true
		} else {
			if rec.Timestamp.Before(r.MinTime) {
				r.MinTime = rec.Timestamp
			}
			if rec.Timestamp.After(r.MaxTime) {
				r.MaxTime = rec.Timestamp
			}
		}

		var cost float64
		priced := true
		if entry, ok := table.Lookup(rec.Provider, rec.Model); ok {
			cost = entry.Cost(rec.InputTokens, rec.OutputTokens)
		} else {
			priced = false
			r.Unpriced++
			key := pricing.Key(rec.Provider, rec.Model)
			if warn != nil && !warnedMissing[key] {
				warnedMissing[key] = true
				io.WriteString(warn, "warning: no pricing entry for "+key+"; cost counted as $0.00\n")
			}
		}
		r.TotalCost += cost

		usageFor(r.ByProvider, rec.Provider).add(rec, cost, priced)
		usageFor(r.ByModel, pricing.Key(rec.Provider, rec.Model)).add(rec, cost, priced)
		usageFor(r.ByDay, rec.Timestamp.UTC().Format(dayLayout)).add(rec, cost, priced)
	}
	return r
}

func usageFor(m map[string]*Usage, key string) *Usage {
	u, ok := m[key]
	if !ok {
		u = &Usage{Priced: true}
		m[key] = u
	}
	return u
}

// SortedKeys returns the keys of a usage map in ascending order. Because the
// provider, model and day keys are all sortable strings (days use ISO
// YYYY-MM-DD), lexical order is also the natural presentation order.
func SortedKeys(m map[string]*Usage) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
