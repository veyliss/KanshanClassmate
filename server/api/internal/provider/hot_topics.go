package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const hotTopicsLimit = 10

type HotTopic struct {
	ID      string `json:"id"`
	Rank    int    `json:"rank"`
	Title   string `json:"title"`
	Excerpt string `json:"excerpt"`
	URL     string `json:"url"`
}

func (c *Client) HotTopics(ctx context.Context) ([]HotTopic, error) {
	client, err := c.zhihuSearchClient()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, sourceSearchTimeout)
	defer cancel()
	result, err := client.HotTopics(ctx, hotTopicsLimit)
	if err != nil {
		return nil, searchError(err)
	}

	topics := make([]HotTopic, 0, hotTopicsLimit)
	seen := make(map[string]bool, hotTopicsLimit)
	for index, item := range result.Items[:min(len(result.Items), hotTopicsLimit)] {
		title := hotTopicText(item.Title, 200)
		key := sourceURLKey(item.URL, true)
		if title == "" || key == "" || seen[key] {
			continue
		}
		seen[key] = true
		id := sha256.Sum256([]byte(key))
		topics = append(topics, HotTopic{
			ID: hex.EncodeToString(id[:]), Rank: index + 1, Title: title,
			Excerpt: hotTopicText(item.Summary, 400), URL: item.URL,
		})
	}
	return topics, nil
}

func hotTopicText(raw string, limit int) string {
	return clipKnowledgeText(strings.Join(strings.Fields(plainText(raw)), " "), limit)
}
