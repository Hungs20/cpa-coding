package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

const cacheDiagnosticsLimit = 120

type CacheDiagnostic struct {
	ID             int64    `json:"id"`
	CreatedAt      string   `json:"created_at"`
	Protocol       string   `json:"protocol"`
	Provider       string   `json:"provider"`
	Model          string   `json:"model"`
	Session        string   `json:"session,omitempty"`
	SessionSource  string   `json:"session_source,omitempty"`
	Input          int64    `json:"input_tokens"`
	Output         int64    `json:"output_tokens"`
	Read           int64    `json:"cache_read_tokens"`
	Write          int64    `json:"cache_write_tokens"`
	PayloadSampled bool     `json:"payload_sampled"`
	ToolBytes      int      `json:"tool_output_bytes"`
	CacheDrop      bool     `json:"cache_drop"`
	PreviousID     int64    `json:"previous_id,omitempty"`
	Signals        []string `json:"signals,omitempty"`
}

type cacheSample struct {
	CacheDiagnostic
	created   time.Time
	auth      string
	system    string
	tools     string
	requested string
}

// CacheDiagnostics summarizes completed requests without returning their payloads or identifiers.
func (s *Store) CacheDiagnostics(ctx context.Context) ([]CacheDiagnostic, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, created_at, protocol, provider, auth_id, model, api_key_masked,
       input_tokens, output_tokens, cache_read_tokens, cache_write_tokens,
       CASE WHEN length(CAST(request_headers AS BLOB)) <= 65536 THEN request_headers ELSE '' END,
       CASE WHEN length(CAST(request_body AS BLOB)) <= 1048576 THEN request_body ELSE '' END
FROM request_logs
WHERE status_code >= 200 AND status_code < 300
ORDER BY id DESC LIMIT ?`, cacheDiagnosticsLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var samples []cacheSample
	for rows.Next() {
		var row cacheSample
		var client, headers, body string
		if err := rows.Scan(&row.ID, &row.CreatedAt, &row.Protocol, &row.Provider, &row.auth, &row.Model, &client,
			&row.Input, &row.Output, &row.Read, &row.Write, &headers, &body); err != nil {
			return nil, err
		}
		row.created, _ = time.Parse(time.RFC3339Nano, row.CreatedAt)
		row.inspect(client, headers, body)
		samples = append(samples, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	sort.Slice(samples, func(i, j int) bool {
		if samples[i].created.Equal(samples[j].created) {
			return samples[i].ID < samples[j].ID
		}
		return samples[i].created.Before(samples[j].created)
	})
	previous := make(map[string]cacheSample)
	for i := range samples {
		row := &samples[i]
		if row.Session == "" {
			continue
		}
		base := row.Session
		if prev, ok := previous[base]; ok {
			if row.SessionSource == "inferred" && row.created.Sub(prev.created) > 30*time.Minute {
				row.Session = fmt.Sprintf("%s-%d", base[:8], row.ID)
			} else {
				row.Session = prev.Session
				row.compare(prev)
			}
		}
		previous[base] = *row
	}
	out := make([]CacheDiagnostic, 0, len(samples))
	for i := len(samples) - 1; i >= 0; i-- {
		out = append(out, samples[i].CacheDiagnostic)
	}
	return out, nil
}

func (row *cacheSample) inspect(client, headers, body string) {
	var rawHeaders map[string]string
	_ = json.Unmarshal([]byte(headers), &rawHeaders)
	header := make(map[string]string, len(rawHeaders))
	for key, value := range rawHeaders {
		header[strings.ToLower(key)] = strings.TrimSpace(value)
	}
	var fields map[string]json.RawMessage
	row.PayloadSampled = json.Unmarshal([]byte(body), &fields) == nil && fields != nil
	session := firstNonempty(
		header["x-claude-code-session-id"], header["x-session-id"], header["session-id"],
		header["session_id"], header["conversation_id"], header["conversation-id"],
		jsonString(fields["session_id"]), jsonString(fields["conversation_id"]), jsonString(fields["conversation"]),
	)
	// Claude clients can embed the session ID in structured metadata.user_id.
	if session == "" {
		var meta struct {
			UserID string `json:"user_id"`
		}
		var user struct {
			SessionID string `json:"session_id"`
		}
		if json.Unmarshal(fields["metadata"], &meta) == nil && json.Unmarshal([]byte(meta.UserID), &user) == nil {
			session = strings.TrimSpace(user.SessionID)
		}
	}

	var firstUser json.RawMessage
	if row.PayloadSampled {
		firstUser = row.inspectContent(fields)
	}
	if session != "" {
		row.SessionSource = "explicit"
	} else if len(firstUser) > 0 && client != "" && client != "***" {
		row.SessionSource = "inferred"
		var compact bytes.Buffer
		_ = json.Compact(&compact, firstUser)
		session = compact.String()
	} else {
		return
	}
	scope := ""
	if row.SessionSource == "inferred" {
		scope = header["user-agent"] + "\x00" + row.Protocol
	}
	sum := sha256.Sum256([]byte(row.SessionSource + "\x00" + client + "\x00" + scope + "\x00" + session))
	row.Session = hex.EncodeToString(sum[:12])
}

func (row *cacheSample) inspectContent(fields map[string]json.RawMessage) json.RawMessage {
	row.requested = jsonString(fields["model"])
	system := []json.RawMessage{fields["instructions"], fields["system"], fields["systemInstruction"]}
	row.tools = fingerprint([]json.RawMessage{fields["tools"], fields["tool_choice"], fields["toolConfig"]})
	var firstUser json.RawMessage
	for _, key := range []string{"messages", "input", "contents"} {
		var messages []struct {
			Role    string            `json:"role"`
			Type    string            `json:"type"`
			Content json.RawMessage   `json:"content"`
			Parts   []json.RawMessage `json:"parts"`
			Output  json.RawMessage   `json:"output"`
		}
		if json.Unmarshal(fields[key], &messages) != nil {
			continue
		}
		for _, message := range messages {
			switch message.Role {
			case "system", "developer":
				system = append(system, message.Content)
			case "user":
				if len(firstUser) == 0 {
					firstUser = message.Content
					if len(firstUser) == 0 && len(message.Parts) > 0 {
						firstUser, _ = json.Marshal(message.Parts)
					}
				}
			case "tool", "function":
				row.ToolBytes += len(message.Content)
			}
			if message.Type == "function_call_output" || message.Type == "custom_tool_call_output" {
				row.ToolBytes += len(message.Output)
			}
			blocks := message.Parts
			if len(blocks) == 0 && len(message.Content) > 0 && message.Content[0] == '[' {
				_ = json.Unmarshal(message.Content, &blocks)
			}
			for _, block := range blocks {
				var result struct {
					Type             string          `json:"type"`
					Content          json.RawMessage `json:"content"`
					FunctionResponse json.RawMessage `json:"functionResponse"`
				}
				if json.Unmarshal(block, &result) == nil {
					if result.Type == "tool_result" {
						row.ToolBytes += len(result.Content)
					}
					row.ToolBytes += len(result.FunctionResponse)
				}
			}
		}
	}
	row.system = fingerprint(system)
	if bytes.Equal(firstUser, []byte("null")) || bytes.Equal(firstUser, []byte(`""`)) {
		return nil
	}
	return firstUser
}

func fingerprint(parts []json.RawMessage) string {
	encoded, _ := json.Marshal(parts)
	hash := sha256.Sum256(encoded)
	return fmt.Sprintf("%x", hash)
}

func jsonString(raw json.RawMessage) string {
	var value string
	_ = json.Unmarshal(raw, &value)
	return strings.TrimSpace(value)
}

func firstNonempty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func (row *cacheSample) compare(prev cacheSample) {
	row.PreviousID = prev.ID
	prompt := row.Input + row.Read + row.Write
	previousPrompt := prev.Input + prev.Read + prev.Write
	row.CacheDrop = prompt > 0 && previousPrompt > 0 && row.Read < prev.Read &&
		(prev.Read > 0 && row.Read == 0 || float64(prev.Read)/float64(previousPrompt)-float64(row.Read)/float64(prompt) >= 0.1)

	if row.Model != prev.Model || row.Provider != prev.Provider || row.auth != prev.auth ||
		row.Protocol != prev.Protocol || row.requested != "" && prev.requested != "" && row.requested != prev.requested {
		row.Signals = append(row.Signals, "route_changed")
	}
	if row.PayloadSampled && prev.PayloadSampled {
		if row.system != prev.system {
			row.Signals = append(row.Signals, "system_changed")
		}
		if row.tools != prev.tools {
			row.Signals = append(row.Signals, "tools_changed")
		}
		if row.ToolBytes-prev.ToolBytes >= 4096 {
			row.Signals = append(row.Signals, "tool_output_grew")
		}
	}
}
