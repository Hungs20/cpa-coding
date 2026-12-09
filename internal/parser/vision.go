package parser

import (
	"bytes"
	"encoding/json"
	"strings"
)

var visionQuickTokens = [][]byte{
	[]byte("image_url"),
	[]byte("input_image"),
	[]byte(`"image"`),
	[]byte("inlineData"),
	[]byte("inline_data"),
	[]byte("fileData"),
	[]byte("file_data"),
	[]byte("image/"),
}

// HasVisionContent inspects a raw request body across OpenAI Chat, OpenAI Responses,
// Anthropic Messages, and Gemini formats to determine whether it contains image inputs.
func HasVisionContent(body []byte) bool {
	if len(body) == 0 {
		return false
	}

	// Fast byte pre-check avoids JSON unmarshaling on text-only traffic.
	hit := false
	for _, tok := range visionQuickTokens {
		if bytes.Contains(body, tok) {
			hit = true
			break
		}
	}
	if !hit {
		return false
	}

	var payload struct {
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Input    json.RawMessage `json:"input"`
		Contents []struct {
			Parts []struct {
				InlineData *geminiBlob `json:"inlineData"`
				InlineSnake *geminiBlob `json:"inline_data"`
				FileData   *geminiFile `json:"fileData"`
				FileSnake  *geminiFile `json:"file_data"`
			} `json:"parts"`
		} `json:"contents"`
	}

	if err := json.Unmarshal(body, &payload); err != nil {
		return false
	}

	for _, msg := range payload.Messages {
		if hasVisionInContentParts(msg.Content) {
			return true
		}
	}

	if len(bytes.TrimSpace(payload.Input)) > 0 {
		if hasVisionInResponsesInput(payload.Input) {
			return true
		}
	}

	for _, c := range payload.Contents {
		for _, pt := range c.Parts {
			if isGeminiVisionBlob(pt.InlineData) || isGeminiVisionBlob(pt.InlineSnake) {
				return true
			}
			if isGeminiVisionFile(pt.FileData) || isGeminiVisionFile(pt.FileSnake) {
				return true
			}
		}
	}

	return false
}

type contentPart struct {
	Type     string          `json:"type"`
	ImageURL json.RawMessage `json:"image_url"`
	Source   *struct {
		Type      string `json:"type"`
		MediaType string `json:"media_type"`
	} `json:"source"`
	Content json.RawMessage `json:"content"`
}

func isVisionPart(pt contentPart) bool {
	t := strings.ToLower(strings.TrimSpace(pt.Type))
	switch t {
	case "image_url", "image", "input_image":
		return true
	case "document":
		if pt.Source != nil && strings.HasPrefix(strings.ToLower(strings.TrimSpace(pt.Source.MediaType)), "image/") {
			return true
		}
	}
	if len(bytes.TrimSpace(pt.ImageURL)) > 0 && string(bytes.TrimSpace(pt.ImageURL)) != "null" {
		return true
	}
	return false
}

func hasVisionInContentParts(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return false
	}
	var parts []contentPart
	if err := json.Unmarshal(trimmed, &parts); err != nil {
		return false
	}
	for _, pt := range parts {
		if isVisionPart(pt) {
			return true
		}
	}
	return false
}

func hasVisionInResponsesInput(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return false
	}
	var items []contentPart
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return false
	}
	for _, it := range items {
		if isVisionPart(it) {
			return true
		}
		if hasVisionInContentParts(it.Content) {
			return true
		}
	}
	return false
}

type geminiBlob struct {
	MimeType  string `json:"mimeType"`
	MimeSnake string `json:"mime_type"`
	Data      string `json:"data"`
}

type geminiFile struct {
	MimeType  string `json:"mimeType"`
	MimeSnake string `json:"mime_type"`
}

func isGeminiVisionBlob(b *geminiBlob) bool {
	if b == nil {
		return false
	}
	mt := strings.ToLower(strings.TrimSpace(b.MimeType))
	if mt == "" {
		mt = strings.ToLower(strings.TrimSpace(b.MimeSnake))
	}
	if strings.HasPrefix(mt, "image/") {
		return true
	}
	return mt == "" && strings.TrimSpace(b.Data) != ""
}

func isGeminiVisionFile(f *geminiFile) bool {
	if f == nil {
		return false
	}
	mt := strings.ToLower(strings.TrimSpace(f.MimeType))
	if mt == "" {
		mt = strings.ToLower(strings.TrimSpace(f.MimeSnake))
	}
	return strings.HasPrefix(mt, "image/")
}
