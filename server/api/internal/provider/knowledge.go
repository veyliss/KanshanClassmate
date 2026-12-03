package provider

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"kanshan.local/api/internal/zhihu"
)

const (
	knowledgeSearchTimeout = 6 * time.Second
	knowledgeSearchLimit   = 4
	knowledgeExcerptLimit  = 1200
	knowledgeChunkLimit    = 3
)

type teachingKnowledgeBase struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Keywords     []string          `json:"keywords"`
	DocumentURLs map[string]string `json:"document_urls,omitempty"`
}

func parseTeachingKnowledgeBases(value string) ([]teachingKnowledgeBase, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	var bases []teachingKnowledgeBase
	if err := json.Unmarshal([]byte(value), &bases); err != nil || bases == nil {
		return nil, errors.New("expected a JSON array of teaching knowledge bases")
	}
	seen := make(map[string]bool, len(bases))
	for i := range bases {
		base := &bases[i]
		base.ID = strings.TrimSpace(base.ID)
		base.Name = strings.Join(strings.Fields(base.Name), " ")
		if base.ID == "" || strings.Trim(base.ID, "0123456789") != "" || seen[base.ID] || base.Name == "" || len(base.Keywords) == 0 {
			return nil, errors.New("teaching knowledge bases require unique decimal IDs, names, and keywords")
		}
		seen[base.ID] = true
		for j, keyword := range base.Keywords {
			base.Keywords[j] = normalizedKnowledgeTopic(keyword)
			if base.Keywords[j] == "" {
				return nil, errors.New("teaching knowledge base keywords must be non-empty")
			}
		}
		for document, link := range base.DocumentURLs {
			if document == "" || document != strings.TrimSpace(document) || sourceURLKey(link, false) == "" {
				return nil, errors.New("teaching knowledge document URLs require a document key and a valid HTTPS link")
			}
		}
	}
	return bases, nil
}

func normalizedKnowledgeTopic(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

func selectTeachingKnowledgeBases(bases []teachingKnowledgeBase, options SourceSearchOptions) []teachingKnowledgeBase {
	if options.ZhihuOnly || options.KnowledgeTopic == "" || len(bases) == 0 {
		return nil
	}
	topic := normalizedKnowledgeTopic(options.KnowledgeTopic)
	var selected []teachingKnowledgeBase
	for _, base := range bases {
		for _, keyword := range base.Keywords {
			if matchesKnowledgeKeyword(topic, keyword) {
				selected = append(selected, base)
				break
			}
		}
	}
	return selected
}

func matchesKnowledgeKeyword(topic, keyword string) bool {
	for offset := 0; offset < len(topic); {
		index := strings.Index(topic[offset:], keyword)
		if index < 0 {
			return false
		}
		start := offset + index
		end := start + len(keyword)
		beginsWord := start == 0 || !knowledgeWordByte(topic[start-1]) || !knowledgeWordByte(keyword[0])
		endsWord := end == len(topic) || !knowledgeWordByte(topic[end]) || !knowledgeWordByte(keyword[len(keyword)-1])
		if beginsWord && endsWord {
			return true
		}
		offset = start + 1
	}
	return false
}

func knowledgeWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '_'
}

func searchKnowledgeSources(ctx context.Context, client *zhihu.Client, query string, selected []teachingKnowledgeBase) []Source {
	ctx, cancel := context.WithTimeout(ctx, knowledgeSearchTimeout)
	defer cancel()
	ids := make([]string, 0, len(selected))
	bases := make(map[string]teachingKnowledgeBase, len(selected))
	for _, base := range selected {
		ids = append(ids, base.ID)
		bases[base.ID] = base
	}
	started := time.Now()
	result, err := client.SearchKnowledge(ctx, zhihu.KnowledgeSearchOptions{
		Query: query, KnowledgeBaseIDs: ids, Limit: knowledgeSearchLimit,
	})
	if err != nil {
		logSourceSearch("knowledge_search", started, 0, 0, 0, searchError(err))
		return nil
	}
	sources := make([]Source, 0, knowledgeSearchLimit)
	seen := make(map[string]bool)
	for _, match := range result.Items {
		base, exists := bases[match.KnowledgeBaseID]
		if !exists {
			continue
		}
		source, key := knowledgeSource(match, base)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		sources = append(sources, source)
		if len(sources) == knowledgeSearchLimit {
			break
		}
	}
	logSourceSearch("knowledge_search", started, len(result.Items), len(sources), len(sources), nil)
	return sources
}

func knowledgeSource(match zhihu.KnowledgeMatch, base teachingKnowledgeBase) (Source, string) {
	title := clipKnowledgeText(strings.TrimSpace(plainText(match.DocName)), 160)
	excerpt := knowledgeExcerpt(match.Content)
	if title == "" || excerpt == "" {
		return Source{}, ""
	}
	link := cmp.Or(base.DocumentURLs[match.RecallContentID], match.OriginURL)
	urlKey := sourceURLKey(link, false)
	if urlKey == "" {
		link = ""
	}
	key := match.KnowledgeBaseID + "\x00" + match.RecallContentID
	if match.RecallContentID == "" {
		key += "\x00" + urlKey
		if urlKey == "" {
			key += "\x00" + title + "\x00" + excerpt
		}
	}
	hash := sha256.Sum256([]byte(key))
	return Source{
		ID: hex.EncodeToString(hash[:]), Title: title, Excerpt: excerpt, URL: link,
		Provider: "zhihu", KnowledgeBase: base.Name,
	}, key
}

func knowledgeExcerpt(content []string) string {
	var chunks []string
	remaining := knowledgeExcerptLimit
	for _, value := range content {
		text := strings.TrimSpace(plainText(value))
		if text == "" {
			continue
		}
		if len(chunks) != 0 {
			remaining -= 2 // Allow space for the paragraph break.
		}
		if remaining <= 0 {
			break
		}
		text = clipKnowledgeText(text, remaining)
		chunks = append(chunks, text)
		remaining -= utf8.RuneCountInString(text)
		if len(chunks) == knowledgeChunkLimit || remaining == 0 {
			break
		}
	}
	return strings.Join(chunks, "\n\n")
}

func clipKnowledgeText(text string, limit int) string {
	for index := range text {
		if limit == 0 {
			return strings.TrimSpace(text[:index])
		}
		limit--
	}
	return text
}

func mergeKnowledgeSources(sources, knowledge []Source) []Source {
	if len(knowledge) == 0 {
		return sources
	}
	byURL := make(map[string]int, len(sources))
	for i, source := range sources {
		byURL[sourceURLKey(source.URL, false)] = i
	}
	for _, source := range knowledge {
		if key := sourceURLKey(source.URL, false); key != "" {
			if index, exists := byURL[key]; exists {
				if sources[index].KnowledgeBase == "" {
					sources[index] = source
				}
				continue
			}
			byURL[key] = len(sources)
		}
		sources = append(sources, source)
	}
	return sources
}
