package slack_test

import (
	"encoding/json/v2"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	. "github.com/catatsuy/notify_slack/internal/slack"
	"github.com/google/go-cmp/cmp"
)

type markdownRoundTripper func(*http.Request) (*http.Response, error)

func (f markdownRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestPostMarkdown(t *testing.T) {
	const markdown = "# Title\n\n- **日本語**\n- [Link](https://example.com)\n"
	for _, tt := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"success", http.StatusOK, `{"ok":true,"message":{"text":"private content"}}`, ""},
		{"API error", http.StatusOK, `{"ok":false,"error":"missing_scope"}`, "missing_scope"},
		{"HTTP error", http.StatusTooManyRequests, "private content", "429"},
		{"invalid JSON", http.StatusOK, "private content", "invalid chat.postMessage response"},
		{"missing ok", http.StatusOK, `{}`, "chat.postMessage failed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client, err := NewClientForWebAPI("test-token", slog.New(slog.NewTextHandler(io.Discard, nil)))
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			client.HTTPClient = &http.Client{
				Transport: markdownRoundTripper(func(r *http.Request) (*http.Response, error) {
					calls++
					if r.Method != http.MethodPost || r.URL.String() != "https://slack.com/api/chat.postMessage" {
						t.Errorf("unexpected request: %s %s", r.Method, r.URL)
					}
					if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
						t.Errorf("unexpected Authorization: %q", got)
					}
					if got := r.Header.Get("Content-Type"); got != "application/json" {
						t.Errorf("unexpected Content-Type: %q", got)
					}
					defer r.Body.Close()
					b, err := io.ReadAll(r.Body)
					if err != nil {
						t.Fatal(err)
					}
					var actual map[string]any
					if err := json.Unmarshal(b, &actual); err != nil {
						t.Fatal(err)
					}
					want := map[string]any{
						"channel":       "C12345678",
						"markdown_text": markdown,
						"unfurl_links":  false,
						"unfurl_media":  false,
					}
					if diff := cmp.Diff(want, actual); diff != "" {
						t.Errorf("unexpected request (-want +got):\n%s", diff)
					}
					return &http.Response{
						StatusCode: tt.status,
						Body:       io.NopCloser(strings.NewReader(tt.body)),
					}, nil
				}),
			}
			err = client.PostMarkdown(t.Context(), "C12345678", markdown)
			if tt.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v; want %q", err, tt.want)
			}
			if err != nil && strings.Contains(err.Error(), "private content") {
				t.Error("error leaked response content")
			}
			if calls != 1 {
				t.Errorf("got %d requests; want 1", calls)
			}
		})
	}
}
