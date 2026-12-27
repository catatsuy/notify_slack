package cli

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/catatsuy/notify_slack/internal/slack"
)

func (c *CLI) handleMarkdownMode(ctx context.Context, opts *cliOptions, logger *slog.Logger) int {
	if c.conf.Token == "" {
		fmt.Fprintln(c.errStream, "must specify Slack token for posting Markdown")
		return ExitCodeFail
	}
	if c.conf.ChannelID == "" {
		fmt.Fprintln(c.errStream, "must specify Slack channel id for posting Markdown")
		return ExitCodeFail
	}

	var err error
	c.sClient, err = slack.NewClientForWebAPI(c.conf.Token, logger)
	if err != nil {
		fmt.Fprintln(c.errStream, err)
		return ExitCodeFail
	}

	if err := c.postMarkdown(ctx, opts.filename); err != nil {
		fmt.Fprintln(c.errStream, err)
		return ExitCodeFail
	}

	return ExitCodeOK
}

func (c *CLI) postMarkdown(ctx context.Context, filename string) error {
	reader := c.inputStream
	if filename != "" {
		file, err := os.Open(filename)
		if err != nil {
			return fmt.Errorf("can't open %s: %w", filename, err)
		}
		defer file.Close()
		reader = file
	}

	// Bound the read by the largest possible UTF-8 representation of the character limit.
	const maxBytes = slack.MaxMarkdownCharacters * utf8.UTFMax
	content, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil {
		return fmt.Errorf("failed to read Markdown input: %w", err)
	}
	if len(content) > maxBytes || utf8.RuneCount(content) > slack.MaxMarkdownCharacters {
		return fmt.Errorf("input for Markdown messages is capped at %d characters", slack.MaxMarkdownCharacters)
	}
	if !utf8.Valid(content) {
		return fmt.Errorf("input for Markdown must be valid UTF-8")
	}
	if strings.TrimSpace(string(content)) == "" {
		return fmt.Errorf("input for Markdown is empty")
	}

	return c.sClient.PostMarkdown(ctx, c.conf.ChannelID, string(content))
}
