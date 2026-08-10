// Package pricing loads and validates the per-model pricing table used to turn
// raw token counts into monetary cost.
//
// A pricing file maps a "provider/model" key to the input and output price per
// 1,000 tokens (USD). Both YAML and JSON encodings are supported; the format is
// selected from the file extension (.yaml/.yml or .json). To keep the tool free
// of third-party dependencies, YAML support is intentionally limited to the
// small, documented subset described in the project README.
package pricing

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// PriceEntry holds the per-1,000-token prices for a single provider/model.
type PriceEntry struct {
	InputPricePer1K  float64 `json:"input_price_per_1k_tokens"`
	OutputPricePer1K float64 `json:"output_price_per_1k_tokens"`
}

// Cost returns the cost in USD for the given input and output token counts.
func (e PriceEntry) Cost(inputTokens, outputTokens int) float64 {
	return float64(inputTokens)/1000.0*e.InputPricePer1K +
		float64(outputTokens)/1000.0*e.OutputPricePer1K
}

// Table maps a "provider/model" key to its PriceEntry.
type Table struct {
	Models map[string]PriceEntry `json:"models"`
}

// Key builds the canonical "provider/model" lookup key.
func Key(provider, model string) string {
	return provider + "/" + model
}

// Lookup returns the price entry for a provider/model pair, if present.
func (t Table) Lookup(provider, model string) (PriceEntry, bool) {
	e, ok := t.Models[Key(provider, model)]
	return e, ok
}

// Load reads and validates a pricing table from disk. The encoding is chosen by
// file extension; an unknown extension is parsed as JSON first, then YAML.
func Load(path string) (Table, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Table{}, fmt.Errorf("reading pricing file %q: %w", path, err)
	}

	var t Table
	switch strings.ToLower(filepath.Ext(path)) {
	case ".json":
		t, err = parseJSON(data)
	case ".yaml", ".yml":
		t, err = parseYAML(data)
	default:
		if t, err = parseJSON(data); err != nil {
			t, err = parseYAML(data)
		}
	}
	if err != nil {
		return Table{}, err
	}
	if err := t.validate(); err != nil {
		return Table{}, err
	}
	return t, nil
}

func (t Table) validate() error {
	if len(t.Models) == 0 {
		return fmt.Errorf("pricing table contains no models")
	}
	for key, e := range t.Models {
		if strings.TrimSpace(key) == "" {
			return fmt.Errorf("pricing table contains an empty model key")
		}
		if e.InputPricePer1K < 0 || e.OutputPricePer1K < 0 {
			return fmt.Errorf("pricing entry %q has a negative price", key)
		}
	}
	return nil
}

// parseJSON decodes a strict JSON pricing document. Both price fields are
// required for every entry.
func parseJSON(data []byte) (Table, error) {
	type rawEntry struct {
		In  *float64 `json:"input_price_per_1k_tokens"`
		Out *float64 `json:"output_price_per_1k_tokens"`
	}
	type rawTable struct {
		Models map[string]rawEntry `json:"models"`
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var rt rawTable
	if err := dec.Decode(&rt); err != nil {
		return Table{}, fmt.Errorf("parsing pricing JSON: %w", err)
	}
	if rt.Models == nil {
		return Table{}, fmt.Errorf("parsing pricing JSON: missing 'models' object")
	}

	t := Table{Models: make(map[string]PriceEntry, len(rt.Models))}
	for key, re := range rt.Models {
		if re.In == nil {
			return Table{}, fmt.Errorf("pricing entry %q is missing 'input_price_per_1k_tokens'", key)
		}
		if re.Out == nil {
			return Table{}, fmt.Errorf("pricing entry %q is missing 'output_price_per_1k_tokens'", key)
		}
		t.Models[key] = PriceEntry{InputPricePer1K: *re.In, OutputPricePer1K: *re.Out}
	}
	return t, nil
}

// parseYAML parses the documented YAML subset:
//
//	models:
//	  provider/model:
//	    input_price_per_1k_tokens: 0.0025
//	    output_price_per_1k_tokens: 0.01
//
// It supports comments (# ...), blank lines and either 2- or 4-space
// indentation, but not the full YAML specification. Tabs are rejected.
func parseYAML(data []byte) (Table, error) {
	lines := strings.Split(string(data), "\n")
	models := map[string]PriceEntry{}
	seen := map[string]map[string]bool{}
	var current string
	inModels := false
	modelIndent := -1

	for i, raw := range lines {
		lineNo := i + 1
		line := stripYAMLComment(strings.TrimRight(raw, "\r"))
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.ContainsRune(line, '\t') {
			return Table{}, fmt.Errorf("pricing YAML line %d: tabs are not allowed for indentation", lineNo)
		}

		indent := countIndent(line)
		content := strings.TrimSpace(line)

		if indent == 0 {
			if content == "models:" {
				inModels = true
				continue
			}
			return Table{}, fmt.Errorf("pricing YAML line %d: unexpected top-level entry %q (expected 'models:')", lineNo, content)
		}
		if !inModels {
			return Table{}, fmt.Errorf("pricing YAML line %d: content found outside the 'models:' block", lineNo)
		}

		colon := strings.Index(content, ":")
		if colon < 0 {
			return Table{}, fmt.Errorf("pricing YAML line %d: expected 'key: value' or 'key:'", lineNo)
		}
		key := strings.TrimSpace(content[:colon])
		val := strings.TrimSpace(content[colon+1:])
		if key == "" {
			return Table{}, fmt.Errorf("pricing YAML line %d: empty key", lineNo)
		}

		if val == "" {
			// A model key (mapping).
			if modelIndent == -1 {
				modelIndent = indent
			}
			if indent != modelIndent {
				return Table{}, fmt.Errorf("pricing YAML line %d: inconsistent indentation for model key %q", lineNo, key)
			}
			if _, dup := models[key]; dup {
				return Table{}, fmt.Errorf("pricing YAML line %d: duplicate model %q", lineNo, key)
			}
			models[key] = PriceEntry{}
			seen[key] = map[string]bool{}
			current = key
			continue
		}

		// A scalar field belonging to the current model.
		if current == "" {
			return Table{}, fmt.Errorf("pricing YAML line %d: price field %q before any model key", lineNo, key)
		}
		if indent <= modelIndent {
			return Table{}, fmt.Errorf("pricing YAML line %d: price field %q must be indented deeper than its model", lineNo, key)
		}
		f, err := strconv.ParseFloat(val, 64)
		if err != nil {
			return Table{}, fmt.Errorf("pricing YAML line %d: %q is not a valid number for %q", lineNo, val, key)
		}

		e := models[current]
		switch key {
		case "input_price_per_1k_tokens":
			e.InputPricePer1K = f
		case "output_price_per_1k_tokens":
			e.OutputPricePer1K = f
		default:
			return Table{}, fmt.Errorf("pricing YAML line %d: unknown field %q", lineNo, key)
		}
		models[current] = e
		seen[current][key] = true
	}

	if !inModels {
		return Table{}, fmt.Errorf("pricing YAML: missing top-level 'models:' block")
	}
	for model, fields := range seen {
		if !fields["input_price_per_1k_tokens"] {
			return Table{}, fmt.Errorf("pricing entry %q is missing 'input_price_per_1k_tokens'", model)
		}
		if !fields["output_price_per_1k_tokens"] {
			return Table{}, fmt.Errorf("pricing entry %q is missing 'output_price_per_1k_tokens'", model)
		}
	}
	return Table{Models: models}, nil
}

// stripYAMLComment removes a trailing "# ..." comment. A '#' only starts a
// comment when it is at the start of the content or preceded by whitespace,
// matching the documented subset where keys and numeric values never contain
// '#'.
func stripYAMLComment(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] != '#' {
			continue
		}
		if i == 0 || s[i-1] == ' ' || s[i-1] == '\t' {
			return s[:i]
		}
	}
	return s
}

func countIndent(s string) int {
	n := 0
	for n < len(s) && s[n] == ' ' {
		n++
	}
	return n
}
