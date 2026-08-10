package pricing

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

const eps = 1e-9

func TestPriceEntryCost(t *testing.T) {
	gpt4o := PriceEntry{InputPricePer1K: 0.0025, OutputPricePer1K: 0.01}
	mini := PriceEntry{InputPricePer1K: 0.00015, OutputPricePer1K: 0.0006}

	tests := []struct {
		name     string
		entry    PriceEntry
		in, out  int
		wantCost float64
	}{
		{"gpt4o_1000_500", gpt4o, 1000, 500, 0.0075},   // 1*0.0025 + 0.5*0.01
		{"gpt4o_zero", gpt4o, 0, 0, 0.0},               // no tokens, no cost
		{"gpt4o_500_250", gpt4o, 500, 250, 0.00375},    // 0.5*0.0025 + 0.25*0.01
		{"gpt4o_input_only", gpt4o, 2000, 0, 0.005},    // 2*0.0025
		{"gpt4o_output_only", gpt4o, 0, 1000, 0.01},    // 1*0.01
		{"gpt4o_3000_1500", gpt4o, 3000, 1500, 0.0225}, // 3*0.0025 + 1.5*0.01
		{"mini_10000_5000", mini, 10000, 5000, 0.0045}, // 10*0.00015 + 5*0.0006
		{"mini_200_100", mini, 200, 100, 0.00009},      // 0.2*0.00015 + 0.1*0.0006
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.entry.Cost(tc.in, tc.out)
			if math.Abs(got-tc.wantCost) > eps {
				t.Fatalf("Cost(%d,%d) = %.10f, want %.10f", tc.in, tc.out, got, tc.wantCost)
			}
		})
	}
}

func TestKeyAndLookup(t *testing.T) {
	tbl := Table{Models: map[string]PriceEntry{
		"openai/gpt-4o": {InputPricePer1K: 0.0025, OutputPricePer1K: 0.01},
	}}
	if got := Key("openai", "gpt-4o"); got != "openai/gpt-4o" {
		t.Fatalf("Key = %q", got)
	}
	if _, ok := tbl.Lookup("openai", "gpt-4o"); !ok {
		t.Fatal("expected lookup hit")
	}
	if _, ok := tbl.Lookup("cohere", "command-r"); ok {
		t.Fatal("expected lookup miss")
	}
}

const yamlDoc = `# comment line
models:
  openai/gpt-4o:
    input_price_per_1k_tokens: 0.0025   # inline comment
    output_price_per_1k_tokens: 0.01
  openai/gpt-4o-mini:
    input_price_per_1k_tokens: 0.00015
    output_price_per_1k_tokens: 0.0006
`

const jsonDoc = `{
  "models": {
    "openai/gpt-4o": {"input_price_per_1k_tokens": 0.0025, "output_price_per_1k_tokens": 0.01},
    "openai/gpt-4o-mini": {"input_price_per_1k_tokens": 0.00015, "output_price_per_1k_tokens": 0.0006}
  }
}`

func writeTemp(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write temp: %v", err)
	}
	return p
}

func TestLoadYAMLAndJSONAgree(t *testing.T) {
	yPath := writeTemp(t, "pricing.yaml", yamlDoc)
	jPath := writeTemp(t, "pricing.json", jsonDoc)

	yTable, err := Load(yPath)
	if err != nil {
		t.Fatalf("load yaml: %v", err)
	}
	jTable, err := Load(jPath)
	if err != nil {
		t.Fatalf("load json: %v", err)
	}

	if len(yTable.Models) != 2 || len(jTable.Models) != 2 {
		t.Fatalf("expected 2 models each, got yaml=%d json=%d", len(yTable.Models), len(jTable.Models))
	}
	for key, ye := range yTable.Models {
		je, ok := jTable.Models[key]
		if !ok {
			t.Fatalf("json missing %q", key)
		}
		if math.Abs(ye.InputPricePer1K-je.InputPricePer1K) > eps ||
			math.Abs(ye.OutputPricePer1K-je.OutputPricePer1K) > eps {
			t.Fatalf("entry mismatch for %q: yaml=%+v json=%+v", key, ye, je)
		}
	}
	e := yTable.Models["openai/gpt-4o"]
	if math.Abs(e.InputPricePer1K-0.0025) > eps || math.Abs(e.OutputPricePer1K-0.01) > eps {
		t.Fatalf("unexpected gpt-4o entry: %+v", e)
	}
}

func TestLoadYAMLFourSpaceIndentAndComments(t *testing.T) {
	doc := "models:\n    a/b:\n        input_price_per_1k_tokens: 1.0\n        output_price_per_1k_tokens: 2.0\n"
	p := writeTemp(t, "p.yaml", doc)
	tbl, err := Load(p)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	e, ok := tbl.Models["a/b"]
	if !ok || e.InputPricePer1K != 1.0 || e.OutputPricePer1K != 2.0 {
		t.Fatalf("unexpected table: %+v", tbl.Models)
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name    string
		file    string
		content string
	}{
		{"yaml_tab_indent", "p.yaml", "models:\n\topenai/gpt-4o:\n\t\tinput_price_per_1k_tokens: 1\n"},
		{"yaml_missing_output", "p.yaml", "models:\n  a/b:\n    input_price_per_1k_tokens: 1.0\n"},
		{"yaml_unknown_field", "p.yaml", "models:\n  a/b:\n    input_price_per_1k_tokens: 1.0\n    output_price_per_1k_tokens: 2.0\n    bogus: 3.0\n"},
		{"yaml_bad_number", "p.yaml", "models:\n  a/b:\n    input_price_per_1k_tokens: abc\n    output_price_per_1k_tokens: 2.0\n"},
		{"yaml_top_level_junk", "p.yaml", "version: 1\nmodels:\n  a/b:\n    input_price_per_1k_tokens: 1.0\n    output_price_per_1k_tokens: 2.0\n"},
		{"yaml_no_models", "p.yaml", "prices:\n  a/b: 1.0\n"},
		{"yaml_empty", "p.yaml", "# only a comment\n"},
		{"yaml_negative", "p.yaml", "models:\n  a/b:\n    input_price_per_1k_tokens: -1.0\n    output_price_per_1k_tokens: 2.0\n"},
		{"json_missing_field", "p.json", `{"models":{"a/b":{"input_price_per_1k_tokens":1.0}}}`},
		{"json_unknown_field", "p.json", `{"models":{"a/b":{"input_price_per_1k_tokens":1.0,"output_price_per_1k_tokens":2.0}},"extra":1}`},
		{"json_no_models", "p.json", `{"prices":{}}`},
		{"json_bad_syntax", "p.json", `{not json`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := writeTemp(t, tc.file, tc.content)
			if _, err := Load(p); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope.yaml")); err == nil {
		t.Fatal("expected error for missing file")
	}
}
