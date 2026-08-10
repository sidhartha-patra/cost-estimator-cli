# LLM Cost Estimator CLI

[![CI](https://github.com/sidhartha-patra/cost-estimator-cli/actions/workflows/ci.yml/badge.svg)](https://github.com/sidhartha-patra/cost-estimator-cli/actions/workflows/ci.yml)
[![Go Reference](https://img.shields.io/badge/go-1.26-00ADD8?logo=go)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

A dependency-free Go CLI that turns a JSONL trace of LLM API calls into a clear
cost and usage report, using a pricing table you control. It is built for teams
who run **many models across many providers** and need answers to questions like
*"how much did we spend on GPT-4o last Tuesday?"* or *"what is our p95 latency on
Claude?"* — without shipping trace logs to a third-party SaaS.

> **Zero third-party dependencies.** Everything — JSONL parsing, YAML/JSON config
> loading, aggregation, percentile math, and table rendering — is implemented on
> the Go standard library only.

---

## 1. Problem statement

As an organization adopts LLMs, spend fragments across providers (OpenAI,
Anthropic, Google, Mistral, self-hosted, ...) and dozens of model versions, each
with different input/output token prices. Provider dashboards report *their*
slice only, are often delayed, and rarely break cost down by the dimensions
engineering teams care about: **per feature, per model, per day, per request
class**. The result is poor cost attribution and no early-warning signal when a
prompt change quietly triples token usage.

Most teams already emit a request log for observability. **This tool treats that
log as the source of truth.** Given a newline-delimited JSON (JSONL) trace of
calls plus a pricing table, it produces an auditable FinOps report entirely
offline. It is intentionally a *reporting* tool over already-collected data — it
performs no network calls and integrates with no provider API.

### Goals

- Accurate, hand-verifiable cost math from raw token counts.
- Attribution by **provider**, by **model**, and a **daily trend**.
- **Latency percentiles** (p50/p95/p99) per model when the trace carries them.
- Robustness: a handful of corrupt log lines must never abort a report.
- No third-party dependencies; trivial to audit, build, and vendor.

### Non-goals

- Live API metering or billing reconciliation (see [Limitations](#9-limitations--scope)).
- Maintaining a canonical, always-current price list (prices are *your* config).
- Streaming/continuous aggregation of unbounded logs (it reads a file per run).

---

## 2. How it works

```
 trace.jsonl ─┐
              ├─▶ trace.Parse ──▶ []Record ─┐
 pricing.yaml ┘   (skips bad lines)         ├─▶ aggregate.Build ──▶ report.Render ──▶ stdout
                  pricing.Load ──▶ Table ───┘   (cost + percentiles)   (aligned tables)
```

The codebase is split into small, independently tested packages:

| Package | Responsibility |
| --- | --- |
| `internal/trace` | Parse JSONL into validated `Record`s; skip & count malformed lines. |
| `internal/pricing` | Load and validate a YAML/JSON pricing table; compute per-call cost. |
| `internal/aggregate` | Group usage/cost by provider, model, and UTC day; compute latency percentiles. |
| `internal/report` | Render deterministic, fixed-width plain-text tables. |
| `main.go` | `flag`-based CLI wiring the pipeline together. |

---

## 3. Trace format specification

The trace file is **JSONL**: one JSON object per line. Blank lines are ignored.
Any line that is not valid JSON, or is missing a required field, is **skipped
with a warning to stderr** and counted in the report's `Malformed lines` total —
the run continues.

| Field | Type | Required | Notes |
| --- | --- | --- | --- |
| `provider` | string | ✅ | e.g. `openai`, `anthropic`. Must be non-empty. |
| `model` | string | ✅ | e.g. `gpt-4o`. Must be non-empty. |
| `input_tokens` | integer | ✅ | Prompt tokens. Must be ≥ 0. |
| `output_tokens` | integer | ✅ | Completion tokens. Must be ≥ 0. |
| `timestamp` | string | ✅ | RFC 3339, e.g. `2026-01-01T10:00:00Z`. |
| `duration_ms` | number | ⬜ | Request latency in ms. If absent (or negative/NaN) the record is still counted for cost, but contributes no latency sample. |

Unknown extra fields (e.g. `request_id`, `feature`) are **ignored**, so you can
point the tool at an existing richer log without pre-processing.

Example (`examples/trace.example.jsonl`):

```jsonl
{"provider":"openai","model":"gpt-4o","input_tokens":1200,"output_tokens":600,"timestamp":"2026-02-01T08:15:00Z","duration_ms":1100}
{"provider":"anthropic","model":"claude-3-5-sonnet","input_tokens":2500,"output_tokens":1800,"timestamp":"2026-02-01T18:05:00Z","duration_ms":2100}
```

---

## 4. Pricing config specification

The pricing file maps a `provider/model` key to its price per **1,000 tokens**
(USD). Both **YAML** and **JSON** are supported; the format is chosen from the
file extension (`.yaml`/`.yml` or `.json`).

| Field | Type | Required | Notes |
| --- | --- | --- | --- |
| `input_price_per_1k_tokens` | number | ✅ | USD per 1,000 input tokens. Must be ≥ 0. |
| `output_price_per_1k_tokens` | number | ✅ | USD per 1,000 output tokens. Must be ≥ 0. |

### YAML (recommended — supports comments)

```yaml
# Prices are USD per 1,000 tokens.
models:
  openai/gpt-4o:
    input_price_per_1k_tokens: 0.0025
    output_price_per_1k_tokens: 0.01
  anthropic/claude-3-5-sonnet:
    input_price_per_1k_tokens: 0.003
    output_price_per_1k_tokens: 0.015
```

### JSON (equivalent)

```json
{
  "models": {
    "openai/gpt-4o": {
      "input_price_per_1k_tokens": 0.0025,
      "output_price_per_1k_tokens": 0.01
    }
  }
}
```

A ready-to-use example lives at [`examples/pricing.example.yaml`](examples/pricing.example.yaml)
(and `.json`). The loader is **strict**: it rejects unknown fields, negative
prices, tabs in YAML indentation, and entries missing either price field, so a
typo fails loudly instead of silently mispricing.

> ⚠️ **Pricing disclaimer.** All prices shipped in this repo are **illustrative
> examples only** and are **not** guaranteed to match any provider's current
> real-world rates. You must supply and maintain your own pricing table.

#### Supported YAML subset

To stay dependency-free, the YAML loader implements a **documented subset** — not
the full YAML spec. It supports: the top-level `models:` map, one nesting level
of `provider/model` keys, the two numeric price fields, `#` comments, blank
lines, and 2- or 4-space indentation. Tabs, anchors, flow collections, multi-doc
streams, etc. are not supported. For anything exotic, use the JSON format.

---

## 5. Cost model & methodology

- **Per-call cost** = `input_tokens/1000 × input_price + output_tokens/1000 × output_price`.
- **Unpriced records** — if a `provider/model` is absent from the pricing table,
  its token usage is still aggregated but its cost is counted as `$0.0000`; it is
  flagged with `*` in the model table, warned once on stderr, and tallied under
  `Unpriced records`.
- **Daily grouping** uses the **UTC** calendar date of each `timestamp`, so a
  report is stable regardless of the machine's local timezone.
- **Latency percentiles** use the **nearest-rank** method: for `N` sorted
  samples, the `p`-th percentile is `sorted[ceil(p/100 × N) − 1]`. This is exact,
  deterministic, and needs no interpolation.

---

## 6. Sample report output

Running against the checked-in fixture:

```text
LLM Cost & Usage Report
=======================

Summary
-------
Records processed   : 9
Malformed lines     : 2
Unpriced records    : 1
Total input tokens  : 23,200
Total output tokens : 12,150
Total cost (USD)    : $0.0992
Time range (UTC)    : 2026-01-01T10:00:00Z .. 2026-01-03T15:00:00Z

Cost & Usage by Provider
------------------------
Provider   Requests  Input Tokens  Output Tokens  Cost (USD)
--------   --------  ------------  -------------  ----------
anthropic         2         5,500          2,800     $0.0585
cohere            1         1,000          1,000     $0.0000
openai            6        16,700          8,350     $0.0406

Cost & Usage by Model
---------------------
Model                        Requests  Input Tokens  Output Tokens  Cost (USD)
-----                        --------  ------------  -------------  ----------
anthropic/claude-3-5-sonnet         2         5,500          2,800     $0.0585
cohere/command-r *                  1         1,000          1,000     $0.0000
openai/gpt-4o                       4         4,700          2,350     $0.0353
openai/gpt-4o-mini                  2        12,000          6,000     $0.0054
* No pricing entry found; cost counted as $0.0000. Add the model to your pricing file.

Daily Cost Trend (UTC)
----------------------
Date        Requests  Input Tokens  Output Tokens  Cost (USD)
----        --------  ------------  -------------  ----------
2026-01-01         3         4,500          2,300     $0.0249
2026-01-02         3         7,500          3,750     $0.0682
2026-01-03         3        11,200          6,100     $0.0060

Latency by Model (ms)
---------------------
Model                        Samples   p50   p95   p99
-----                        -------   ---   ---   ---
anthropic/claude-3-5-sonnet        1  2500  2500  2500
cohere/command-r                   1   600   600   600
openai/gpt-4o                      4   900  1800  1800
openai/gpt-4o-mini                 2   300   450   450
```

Warnings (malformed lines, unpriced models) are written to **stderr**, so the
report on **stdout** stays clean and pipe-friendly.

---

## 7. Usage

Requires **Go 1.26+**.

```sh
# Build
go build ./...

# Run the full test suite (unit + golden-file integration tests)
go test ./... -v

# Run against the bundled example data
go run . --trace examples/trace.example.jsonl --pricing examples/pricing.example.yaml

# Or build a binary and run it
go build -o cost-estimator .
./cost-estimator --trace testdata/trace.jsonl --pricing testdata/pricing.yaml
```

### Flags

| Flag | Default | Description |
| --- | --- | --- |
| `--trace` | `trace.jsonl` | Path to the JSONL trace file. |
| `--pricing` | `pricing.yaml` | Path to the pricing config (YAML or JSON). |
| `--version` | — | Print the version and exit. |

Exit codes: `0` success, `1` runtime error (bad/missing file), `2` usage error.

---

## 8. Testing & the golden file

The suite includes table-driven unit tests for pricing math, aggregation,
malformed-line handling, and percentile calculation, plus a **golden-file
integration test** (`main_test.go`) that runs the whole CLI against
`testdata/trace.jsonl` + `testdata/pricing.yaml` and compares stdout byte-for-byte
against [`testdata/golden_report.txt`](testdata/golden_report.txt).

If you intentionally change the report format, regenerate the golden file and
review the diff:

```sh
go test . -run TestGoldenReport -update
```

> Line endings are pinned to LF via `.gitattributes` so the byte comparison is
> stable across Linux, macOS, and Windows.

---

## 9. Limitations & scope

- **Illustrative pricing.** The bundled price tables are examples, **not**
  authoritative or current rates. Cost accuracy is entirely a function of the
  pricing file *you* maintain.
- **No API integration.** The tool never contacts a provider. It operates purely
  on already-collected trace logs; it cannot discover usage you did not log.
- **Token counts are trusted as-is.** It does not re-tokenize prompts; it sums
  the `input_tokens`/`output_tokens` your log recorded.
- **Cached/discounted pricing is not modeled.** Prompt caching, batch discounts,
  committed-use tiers, and per-request minimums are out of scope; extend the
  pricing schema if you need them.
- **Whole-file, in-memory.** Each run reads one trace file into memory. This is
  ample for millions of records but is not a streaming pipeline for unbounded
  logs.
- **YAML subset.** The dependency-free YAML loader supports only the documented
  subset (see §4). Use JSON for anything beyond it.

---

## 10. Project layout

```
cost-estimator-cli/
├── main.go                     # CLI entry point (flag-based)
├── main_test.go                # Golden-file integration test + CLI tests
├── go.mod
├── internal/
│   ├── trace/                  # JSONL parsing + malformed-line handling
│   ├── pricing/                # YAML/JSON pricing loader + cost math
│   ├── aggregate/              # Grouping + latency percentiles
│   └── report/                 # Fixed-width table rendering
├── testdata/                   # Fixtures + checked-in golden report
├── examples/                   # Runnable example trace & pricing files
└── .github/workflows/ci.yml    # build + vet + test on push/PR
```

---

## 11. License

[MIT](LICENSE) © 2026 Sidhartha Patra.
