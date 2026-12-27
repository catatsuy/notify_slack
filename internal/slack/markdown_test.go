package slack_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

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

type markdownDeadlineBody struct {
	ctx context.Context
}

func (b *markdownDeadlineBody) Read(_ []byte) (int, error) {
	<-b.ctx.Done()
	return 0, b.ctx.Err()
}

func (b *markdownDeadlineBody) Close() error {
	return nil
}

func TestPostMarkdownDeadline(t *testing.T) {
	for _, tt := range []struct {
		name          string
		stallBody     bool
		parentTimeout time.Duration
		want          time.Duration
	}{
		{"response headers", false, 0, 30 * time.Second},
		{"response body", true, 0, 30 * time.Second},
		{"earlier parent deadline", true, 2 * time.Second, 2 * time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client, err := NewClientForWebAPI("test-token", slog.New(slog.NewTextHandler(io.Discard, nil)))
				if err != nil {
					t.Fatal(err)
				}

				client.HTTPClient = &http.Client{
					Transport: markdownRoundTripper(func(r *http.Request) (*http.Response, error) {
						defer r.Body.Close()
						if !tt.stallBody {
							<-r.Context().Done()
							return nil, r.Context().Err()
						}
						return &http.Response{
							StatusCode: http.StatusOK,
							Body:       &markdownDeadlineBody{ctx: r.Context()},
						}, nil
					}),
				}

				ctx := t.Context()
				if tt.parentTimeout > 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, tt.parentTimeout)
					defer cancel()
				}
				start := time.Now()
				if err := client.PostMarkdown(ctx, "C12345678", "- item"); !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("error = %v; want context deadline exceeded", err)
				}
				if elapsed := time.Since(start); elapsed != tt.want {
					t.Errorf("elapsed time = %v; want %v", elapsed, tt.want)
				}
			})
		})
	}
}
