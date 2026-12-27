package slack

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"time"
)

const MaxMarkdownCharacters = 12000

const markdownRequestTimeout = 30 * time.Second

// PostMarkdown sends standard Markdown without converting it to Slack's mrkdwn.
func (c *Client) PostMarkdown(ctx context.Context, channelID, markdown string) error {
	payload := struct {
		Channel      string `json:"channel"`
		MarkdownText string `json:"markdown_text"`
		UnfurlLinks  bool   `json:"unfurl_links"`
		UnfurlMedia  bool   `json:"unfurl_media"`
	}{
		Channel:      channelID,
		MarkdownText: markdown,
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to encode Markdown message: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, markdownRequestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://slack.com/api/chat.postMessage", bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)

	res, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("chat.postMessage: %w", err)
	}
	defer res.Body.Close()

	// Slack may return HTTP 200 even when the API operation fails.
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("chat.postMessage: status code: %d", res.StatusCode)
	}

	body, err := io.ReadAll(res.Body)
	if err != nil {
		return fmt.Errorf("failed to read chat.postMessage response: %w", err)
	}
	var result struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		// Do not log the response because it may contain the posted message.
		return fmt.Errorf("invalid chat.postMessage response")
	}
	if !result.OK {
		if result.Error == "" {
			return fmt.Errorf("chat.postMessage failed")
		}
		return fmt.Errorf("chat.postMessage: %s", result.Error)
	}

	return nil
}
