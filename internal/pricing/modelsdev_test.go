package pricing

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchModelsDevCanonicalPriority(t *testing.T) {
	mockJSON := `{
		"reseller": {
			"id": "reseller",
			"models": {
				"anthropic/claude-sonnet-4-6": {
					"id": "anthropic/claude-sonnet-4-6",
					"name": "Reseller Sonnet",
					"cost": {"input": 9.99, "output": 99.0, "cache_read": 1.0}
				},
				"custom-reseller-only": {
					"id": "custom-reseller-only",
					"name": "Reseller Only",
					"cost": {"input": 0.5, "output": 1.5}
				}
			}
		},
		"anthropic": {
			"id": "anthropic",
			"models": {
				"claude-sonnet-4-6": {
					"id": "claude-sonnet-4-6",
					"name": "Claude Sonnet 4.6",
					"cost": {"input": 3.0, "output": 15.0, "cache_read": 0.3, "cache_write": 3.75}
				},
				"free-zero": {
					"id": "free-zero",
					"name": "Free Zero",
					"cost": {"input": 0, "output": 0}
				}
			}
		}
	}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(mockJSON))
	}))
	defer srv.Close()

	entries, err := FetchModelsDev(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("FetchModelsDev: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 priced models, got %d: %+v", len(entries), entries)
	}

	matched, ok := Match("claude-sonnet-4-6", entries)
	if !ok {
		t.Fatal("expected claude-sonnet-4-6 match")
	}
	if matched.Provider != "anthropic" || matched.InputPer1M != 3.0 || matched.Source != "models.dev" {
		t.Fatalf("canonical provider should win over reseller, got %+v", matched)
	}
}
