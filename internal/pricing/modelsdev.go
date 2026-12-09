package pricing

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// DefaultModelsDevURL is the public pricing & model metadata endpoint on models.dev.
const DefaultModelsDevURL = "https://models.dev/api.json"

// canonicalProviders lists upstream model creators in priority order so canonical
// direct pricing takes precedence over third-party resellers when model IDs collide.
var canonicalProviders = []string{
	"anthropic",
	"openai",
	"google",
	"deepseek",
	"xai",
	"mistral",
	"cohere",
	"alibaba",
	"minimax",
	"moonshotai",
	"zhipuai",
	"zai",
	"perplexity",
}

type modelsDevProvider struct {
	ID     string                    `json:"id"`
	Name   string                    `json:"name"`
	Models map[string]modelsDevModel `json:"models"`
}

type modelsDevModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Cost *struct {
		Input      float64 `json:"input"`
		Output     float64 `json:"output"`
		CacheRead  float64 `json:"cache_read"`
		CacheWrite float64 `json:"cache_write"`
	} `json:"cost"`
}

// FetchModelsDev fetches and parses USD per 1M token pricing from models.dev/api.json.
func FetchModelsDev(ctx context.Context, endpoint string) ([]ModelPricing, error) {
	if strings.TrimSpace(endpoint) == "" {
		endpoint = DefaultModelsDevURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build models.dev request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "cpa-coding/1.0")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch models.dev: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("models.dev returned HTTP %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("read models.dev body: %w", err)
	}

	var catalog map[string]modelsDevProvider
	if err := json.Unmarshal(raw, &catalog); err != nil {
		return nil, fmt.Errorf("parse models.dev json: %w", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	seen := make(map[string]ModelPricing)

	addProvider := func(provKey string, prov modelsDevProvider) {
		provName := strings.ToLower(strings.TrimSpace(provKey))
		if prov.ID != "" {
			provName = strings.ToLower(strings.TrimSpace(prov.ID))
		}
		for modelKey, m := range prov.Models {
			if m.Cost == nil {
				continue
			}
			// Skip zero/unpriced entries unless they have at least input or output cost
			if m.Cost.Input <= 0 && m.Cost.Output <= 0 && m.Cost.CacheRead <= 0 {
				continue
			}
			rawID := m.ID
			if rawID == "" {
				rawID = modelKey
			}
			norm := NormalizeModel(rawID)
			if norm == "" {
				continue
			}
			if _, exists := seen[norm]; exists {
				continue
			}
			display := strings.TrimSpace(m.Name)
			if display == "" {
				display = norm
			}
			seen[norm] = ModelPricing{
				ModelPattern:    norm,
				DisplayName:     display,
				Provider:        provName,
				Source:          "models.dev",
				InputPer1M:      m.Cost.Input,
				OutputPer1M:     m.Cost.Output,
				CacheReadPer1M:  m.Cost.CacheRead,
				CacheWritePer1M: m.Cost.CacheWrite,
				UpdatedAt:       now,
			}
		}
	}

	// Pass 1: canonical creators first
	visited := make(map[string]bool, len(canonicalProviders))
	for _, cp := range canonicalProviders {
		if prov, ok := catalog[cp]; ok {
			visited[cp] = true
			addProvider(cp, prov)
		}
	}
	// Pass 2: remaining providers
	for k, prov := range catalog {
		if visited[k] {
			continue
		}
		addProvider(k, prov)
	}

	out := make([]ModelPricing, 0, len(seen))
	for _, item := range seen {
		out = append(out, item)
	}
	return out, nil
}
