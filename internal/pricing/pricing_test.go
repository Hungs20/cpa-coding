package pricing

import (
	"math"
	"testing"
)

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) < 1e-9
}

func TestMatchExactAndPrefix(t *testing.T) {
	catalog := DefaultPricing()

	cases := []struct {
		input   string
		wantPat string
		wantOK  bool
	}{
		{"claude-sonnet-4-6", "claude-sonnet-4-6", true},
		{"anthropic/claude-sonnet-4-5-20250929", "claude-sonnet-4-5", true},
		{"claude-opus-4-6-20260101", "claude-opus-4-6", true},
		{"gpt-4o-mini-2024-07-18", "gpt-4o-mini", true},
		{"gpt-4o-2024-11-20", "gpt-4o", true},
		{"models/gemini-2.5-pro-preview", "gemini-2.5-pro", true},
		{"unknown-model-xyz", "", false},
		{"", "", false},
	}

	for _, tc := range cases {
		got, ok := Match(tc.input, catalog)
		if ok != tc.wantOK {
			t.Fatalf("Match(%q) ok = %v, want %v", tc.input, ok, tc.wantOK)
		}
		if ok && got.ModelPattern != tc.wantPat {
			t.Fatalf("Match(%q) pattern = %q, want %q", tc.input, got.ModelPattern, tc.wantPat)
		}
	}
}

func TestCalculateCostAndCacheSavings(t *testing.T) {
	catalog := DefaultPricing()
	p, ok := Match("claude-sonnet-4-6", catalog)
	if !ok {
		t.Fatal("expected claude-sonnet-4-6 pricing")
	}

	usage := TokenUsage{
		InputTokens:      100_000, // $3.00/M -> $0.30
		OutputTokens:     50_000,  // $15.00/M -> $0.75
		CacheReadTokens:  200_000, // $0.30/M -> $0.06
		CacheWriteTokens: 40_000,  // $3.75/M -> $0.15
	}

	cost, savings := CalculateCost(usage, p)
	wantCost := 0.30 + 0.75 + 0.06 + 0.15 // 1.26
	wantSavings := 200_000 * (3.00 - 0.30) / 1_000_000.0 // 0.54

	if !almostEqual(cost, wantCost) {
		t.Fatalf("cost = %.8f, want %.8f", cost, wantCost)
	}
	if !almostEqual(savings, wantSavings) {
		t.Fatalf("savings = %.8f, want %.8f", savings, wantSavings)
	}
}
