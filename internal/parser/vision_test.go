package parser

import "testing"

func TestHasVisionContent(t *testing.T) {
	cases := []struct {
		name string
		body string
		want bool
	}{
		{
			name: "openai chat image_url",
			body: `{"model":"deepseek-chat","messages":[{"role":"user","content":[{"type":"text","text":"describe"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AAA"}}]}]}`,
			want: true,
		},
		{
			name: "openai responses input_image",
			body: `{"model":"gpt-4","input":[{"role":"user","content":[{"type":"input_image","image_url":"https://example.com/a.png"}]}]}`,
			want: true,
		},
		{
			name: "anthropic image block",
			body: `{"model":"claude","messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AAA"}}]}]}`,
			want: true,
		},
		{
			name: "gemini inlineData image",
			body: `{"contents":[{"parts":[{"inlineData":{"mimeType":"image/jpeg","data":"AAA"}}]}]}`,
			want: true,
		},
		{
			name: "gemini audio inlineData should be false",
			body: `{"contents":[{"parts":[{"inlineData":{"mimeType":"audio/mp3","data":"AAA"}}]}]}`,
			want: false,
		},
		{
			name: "plain text mentioning image_url and inlineData must be false",
			body: `{"model":"deepseek-chat","messages":[{"role":"user","content":"Explain how image_url and inlineData work in JSON"}]}`,
			want: false,
		},
		{
			name: "empty body",
			body: ``,
			want: false,
		},
	}

	for _, tc := range cases {
		got := HasVisionContent([]byte(tc.body))
		if got != tc.want {
			t.Fatalf("%s: HasVisionContent() = %v, want %v", tc.name, got, tc.want)
		}
	}
}
