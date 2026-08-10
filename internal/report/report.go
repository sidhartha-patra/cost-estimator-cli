// Package report renders an aggregated cost/usage Report as clean, fixed-width
// plain-text tables suitable for a terminal or a CI log. Column alignment is
// implemented directly (no third-party table library) so the output is fully
// deterministic and dependency-free.
package report

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/sidhartha-patra/cost-estimator-cli/internal/aggregate"
)

// align describes how a column's cells are padded.
type align int

const (
	alignLeft align = iota
	alignRight
)

type column struct {
	header string
	align  align
}

// colGap is the number of spaces separating adjacent columns.
const colGap = "  "

// Render writes the full report for r to w.
func Render(w io.Writer, r *aggregate.Report) {
	fmt.Fprintln(w, "LLM Cost & Usage Report")
	fmt.Fprintln(w, "=======================")
	fmt.Fprintln(w)

	renderSummary(w, r)
	fmt.Fprintln(w)
	renderProviderTable(w, r)
	fmt.Fprintln(w)
	renderModelTable(w, r)
	fmt.Fprintln(w)
	renderDailyTable(w, r)

	if hasAnyLatency(r) {
		fmt.Fprintln(w)
		renderLatencyTable(w, r)
	}
}

func renderSummary(w io.Writer, r *aggregate.Report) {
	fmt.Fprintln(w, "Summary")
	fmt.Fprintln(w, "-------")
	rows := [][2]string{
		{"Records processed", strconv.Itoa(r.TotalRequests)},
		{"Malformed lines", strconv.Itoa(r.Malformed)},
		{"Unpriced records", strconv.Itoa(r.Unpriced)},
		{"Total input tokens", humanInt(r.TotalInput)},
		{"Total output tokens", humanInt(r.TotalOutput)},
		{"Total cost (USD)", money(r.TotalCost)},
		{"Time range (UTC)", timeRange(r)},
	}
	label := 0
	for _, row := range rows {
		if len(row[0]) > label {
			label = len(row[0])
		}
	}
	for _, row := range rows {
		fmt.Fprintf(w, "%-*s : %s\n", label, row[0], row[1])
	}
}

func renderProviderTable(w io.Writer, r *aggregate.Report) {
	fmt.Fprintln(w, "Cost & Usage by Provider")
	fmt.Fprintln(w, "------------------------")
	cols := []column{
		{"Provider", alignLeft},
		{"Requests", alignRight},
		{"Input Tokens", alignRight},
		{"Output Tokens", alignRight},
		{"Cost (USD)", alignRight},
	}
	var rows [][]string
	for _, key := range aggregate.SortedKeys(r.ByProvider) {
		u := r.ByProvider[key]
		rows = append(rows, []string{
			key,
			humanInt(int64(u.Requests)),
			humanInt(u.InputTokens),
			humanInt(u.OutputTokens),
			money(u.Cost),
		})
	}
	renderTable(w, cols, rows)
}

func renderModelTable(w io.Writer, r *aggregate.Report) {
	fmt.Fprintln(w, "Cost & Usage by Model")
	fmt.Fprintln(w, "---------------------")
	cols := []column{
		{"Model", alignLeft},
		{"Requests", alignRight},
		{"Input Tokens", alignRight},
		{"Output Tokens", alignRight},
		{"Cost (USD)", alignRight},
	}
	unpriced := false
	var rows [][]string
	for _, key := range aggregate.SortedKeys(r.ByModel) {
		u := r.ByModel[key]
		name := key
		if !u.Priced {
			name += " *"
			unpriced = true
		}
		rows = append(rows, []string{
			name,
			humanInt(int64(u.Requests)),
			humanInt(u.InputTokens),
			humanInt(u.OutputTokens),
			money(u.Cost),
		})
	}
	renderTable(w, cols, rows)
	if unpriced {
		fmt.Fprintln(w, "* No pricing entry found; cost counted as $0.0000. Add the model to your pricing file.")
	}
}

func renderDailyTable(w io.Writer, r *aggregate.Report) {
	fmt.Fprintln(w, "Daily Cost Trend (UTC)")
	fmt.Fprintln(w, "----------------------")
	cols := []column{
		{"Date", alignLeft},
		{"Requests", alignRight},
		{"Input Tokens", alignRight},
		{"Output Tokens", alignRight},
		{"Cost (USD)", alignRight},
	}
	var rows [][]string
	for _, key := range aggregate.SortedKeys(r.ByDay) {
		u := r.ByDay[key]
		rows = append(rows, []string{
			key,
			humanInt(int64(u.Requests)),
			humanInt(u.InputTokens),
			humanInt(u.OutputTokens),
			money(u.Cost),
		})
	}
	renderTable(w, cols, rows)
}

func renderLatencyTable(w io.Writer, r *aggregate.Report) {
	fmt.Fprintln(w, "Latency by Model (ms)")
	fmt.Fprintln(w, "---------------------")
	cols := []column{
		{"Model", alignLeft},
		{"Samples", alignRight},
		{"p50", alignRight},
		{"p95", alignRight},
		{"p99", alignRight},
	}
	var rows [][]string
	for _, key := range aggregate.SortedKeys(r.ByModel) {
		u := r.ByModel[key]
		if !u.HasLatency() {
			continue
		}
		l := u.Latency()
		rows = append(rows, []string{
			key,
			humanInt(int64(l.Samples)),
			ms(l.P50),
			ms(l.P95),
			ms(l.P99),
		})
	}
	renderTable(w, cols, rows)
}

// renderTable prints a header, an underline and the data rows, padding each
// column to its widest cell and aligning per the column spec.
func renderTable(w io.Writer, cols []column, rows [][]string) {
	widths := make([]int, len(cols))
	for i, c := range cols {
		widths[i] = len(c.header)
	}
	for _, row := range rows {
		for i, cell := range row {
			if i < len(widths) && len(cell) > widths[i] {
				widths[i] = len(cell)
			}
		}
	}

	headerCells := make([]string, len(cols))
	underlineCells := make([]string, len(cols))
	for i, c := range cols {
		headerCells[i] = pad(c.header, widths[i], c.align)
		underlineCells[i] = pad(strings.Repeat("-", len(c.header)), widths[i], c.align)
	}
	fmt.Fprintln(w, strings.TrimRight(strings.Join(headerCells, colGap), " "))
	fmt.Fprintln(w, strings.TrimRight(strings.Join(underlineCells, colGap), " "))

	for _, row := range rows {
		cells := make([]string, len(cols))
		for i := range cols {
			var cell string
			if i < len(row) {
				cell = row[i]
			}
			cells[i] = pad(cell, widths[i], cols[i].align)
		}
		fmt.Fprintln(w, strings.TrimRight(strings.Join(cells, colGap), " "))
	}
}

func pad(s string, width int, a align) string {
	gap := width - len(s)
	if gap <= 0 {
		return s
	}
	if a == alignRight {
		return strings.Repeat(" ", gap) + s
	}
	return s + strings.Repeat(" ", gap)
}

// money formats a USD amount with four decimal places.
func money(v float64) string {
	return fmt.Sprintf("$%.4f", v)
}

// ms formats a millisecond latency value, dropping a trailing ".0".
func ms(v float64) string {
	s := strconv.FormatFloat(v, 'f', 1, 64)
	return strings.TrimSuffix(s, ".0")
}

func timeRange(r *aggregate.Report) string {
	if !r.HasTimeRange {
		return "n/a"
	}
	return r.MinTime.UTC().Format(time.RFC3339) + " .. " + r.MaxTime.UTC().Format(time.RFC3339)
}

func hasAnyLatency(r *aggregate.Report) bool {
	for _, u := range r.ByModel {
		if u.HasLatency() {
			return true
		}
	}
	return false
}

// humanInt renders an integer with thousands separators, e.g. 16700 -> "16,700".
func humanInt(v int64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	digits := strconv.FormatInt(v, 10)
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	n := len(digits)
	for i, ch := range digits {
		if i > 0 && (n-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(ch)
	}
	return b.String()
}
