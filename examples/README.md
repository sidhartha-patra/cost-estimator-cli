# Example configuration & trace files

These files are ready-to-run examples for `cost-estimator`.

| File | Purpose |
| --- | --- |
| `pricing.example.yaml` | Pricing table in YAML (supports comments). |
| `pricing.example.json` | Identical pricing table in JSON (chosen by the `.json` extension). |
| `trace.example.jsonl` | A small JSONL trace, including one malformed line and one line whose model has no pricing entry, to demonstrate graceful handling. |

## ⚠️ Pricing disclaimer

The prices in these files are **illustrative examples only**. They are **not**
guaranteed to reflect any provider's current, real-world pricing. Replace them
with the rates from your own provider agreements and keep them up to date. All
prices are expressed in **USD per 1,000 tokens**.

> Standard JSON does not allow comments, so the disclaimer lives here rather
> than inside `pricing.example.json`. The pricing loader rejects unknown keys,
> so do not add comment keys to the JSON file — use the YAML variant if you want
> inline comments.

## Run

```sh
go run . --trace examples/trace.example.jsonl --pricing examples/pricing.example.yaml
```
