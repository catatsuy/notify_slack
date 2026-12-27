package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/catatsuy/notify_slack/internal/config"
	"github.com/catatsuy/notify_slack/internal/slack"
)

type fakeMarkdownClient struct {
	slack.Slack
	post func(channelID, markdown string) error
}

func (c *fakeMarkdownClient) PostMarkdown(_ context.Context, channelID, markdown string) error {
	return c.post(channelID, markdown)
}

func TestPostMarkdown(t *testing.T) {
	const markdown = "# Title\n\n- **日本語**\n- [Link](https://example.com)\n"
	filename := filepath.Join(t.TempDir(), "article.md")
	if err := os.WriteFile(filename, []byte(markdown), 0600); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		name     string
		input    io.Reader
		filename string
		want     string
	}{
		{"stdin", strings.NewReader(markdown), "", markdown},
		{"file", strings.NewReader("ignored"), filename, markdown},
		{"character limit", strings.NewReader(strings.Repeat("界", slack.MaxMarkdownCharacters)), "", strings.Repeat("界", slack.MaxMarkdownCharacters)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			cl := &CLI{
				inputStream: tt.input,
				conf:        &config.Config{ChannelID: "C12345678"},
				sClient: &fakeMarkdownClient{
					post: func(channelID, content string) error {
						calls++
						if channelID != "C12345678" || content != tt.want {
							t.Error("expected the channel ID and complete, unchanged Markdown")
						}
						return nil
					},
				},
			}
			if err := cl.postMarkdown(t.Context(), tt.filename); err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Errorf("got %d calls; want 1", calls)
			}
		})
	}
}

func TestPostMarkdownInvalidInput(t *testing.T) {
	for _, tt := range []struct {
		name     string
		input    io.Reader
		filename string
		want     string
	}{
		{"empty", strings.NewReader(" \n"), "", "empty"},
		{"over limit", strings.NewReader(strings.Repeat("a", slack.MaxMarkdownCharacters+1)), "", "capped"},
		{"over byte limit", strings.NewReader(strings.Repeat("😀", slack.MaxMarkdownCharacters+1)), "", "capped"},
		{"invalid UTF-8", bytes.NewReader([]byte{0xff}), "", "valid UTF-8"},
		{"read failure", iotest.ErrReader(errors.New("read failed")), "", "read failed"},
		{"missing file", strings.NewReader("unused"), filepath.Join(t.TempDir(), "missing.md"), "can't open"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cl := &CLI{
				inputStream: tt.input,
				conf:        &config.Config{ChannelID: "C12345678"},
				sClient: &fakeMarkdownClient{
					post: func(_, _ string) error {
						t.Fatal("invalid input must not be posted")
						return nil
					},
				},
			}
			if err := cl.postMarkdown(t.Context(), tt.filename); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v; want %q", err, tt.want)
			}
		})
	}
}

func TestPostMarkdownAPIError(t *testing.T) {
	want := errors.New("missing_scope")
	cl := &CLI{
		inputStream: strings.NewReader("- item"),
		conf:        &config.Config{ChannelID: "C12345678"},
		sClient: &fakeMarkdownClient{
			post: func(_, _ string) error { return want },
		},
	}
	if err := cl.postMarkdown(t.Context(), ""); !errors.Is(err, want) {
		t.Errorf("error = %v; want %v", err, want)
	}
}

func TestMarkdownFlags(t *testing.T) {
	for _, tt := range []struct {
		args    []string
		wantErr bool
	}{
		{[]string{"-markdown"}, false},
		{[]string{"-markdown", "article.md"}, false},
		{[]string{"-markdown", "-snippet"}, true},
		{[]string{"-markdown", "-filename", "article.md"}, true},
		{[]string{"-markdown", "-snippet-type", "markdown"}, true},
		{[]string{"-markdown", "-filetype", "markdown"}, true},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			cl := NewCLI(io.Discard, io.Discard, strings.NewReader("- item"), false)
			opts, err := cl.parseFlags(append([]string{"notify_slack"}, tt.args...))
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v; want error = %v", err, tt.wantErr)
			}
			if err == nil && !opts.markdownMode {
				t.Error("expected Markdown mode")
			}
		})
	}
}

func TestHandleMarkdownModeRequiresCredentials(t *testing.T) {
	for _, tt := range []struct {
		conf *config.Config
		want string
	}{
		{&config.Config{ChannelID: "C12345678"}, "Slack token"},
		{&config.Config{Token: "test-token"}, "Slack channel id"},
	} {
		var stderr bytes.Buffer
		cl := &CLI{conf: tt.conf, errStream: &stderr}
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		if status := cl.handleMarkdownMode(t.Context(), &cliOptions{}, logger); status != ExitCodeFail {
			t.Errorf("exit status = %d; want %d", status, ExitCodeFail)
		}
		if !strings.Contains(stderr.String(), tt.want) {
			t.Errorf("stderr = %q; want %q", stderr.String(), tt.want)
		}
	}
}
