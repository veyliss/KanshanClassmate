package provider

import (
	"cmp"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

var sourceWord = regexp.MustCompile(`[\p{Han}]+|[a-z][a-z0-9_+#]*`)

// Han bigrams give short Chinese queries a lexical signal without a segmenter.
// Ordinary Latin tokens preserve identifiers such as Mutex, C++ and CSS.
func sourceSearchTerms(text string) map[string]struct{} {
	terms := make(map[string]struct{})
	for _, word := range sourceWord.FindAllString(strings.ToLower(text), -1) {
		runes := []rune(word)
		if unicode.Is(unicode.Han, runes[0]) {
			for i := 1; i < len(runes); i++ {
				term := string(runes[i-1 : i+1])
				switch term {
				case "如何", "怎么", "为什", "什么", "时候", "可以", "这个", "这段", "官方", "文档", "原文", "资料", "一下":
				default:
					terms[term] = struct{}{}
				}
			}
		} else {
			switch word {
			case "a", "an", "the", "to", "of", "in", "how", "why", "is", "and":
			default:
				terms[word] = struct{}{}
			}
		}
	}
	return terms
}

func sourceRelevance(source Source, terms map[string]struct{}) (score int, relevant bool) {
	title := sourceSearchTerms(source.Title)
	body := sourceSearchTerms(clipKnowledgeText(source.Excerpt, 1600))
	var path map[string]struct{}
	if u, err := url.Parse(source.URL); err == nil {
		path = sourceSearchTerms(u.Path)
	}
	matched := 0
	for term := range terms {
		_, inTitle := title[term]
		_, inBody := body[term]
		_, inPath := path[term]
		if inTitle || inBody {
			matched++
		}
		if inTitle {
			score += 5
		}
		if inBody {
			score += 2
		}
		if inPath {
			score++
		}
	}
	minimum := min(len(terms), max(2, min(3, (len(terms)+2)/3)))
	return score, matched >= minimum
}

func documentationFilter(query string) string {
	query = strings.ToLower(query)
	terms := sourceSearchTerms(query)
	_, mdn := terms["mdn"]
	_, w3c := terms["w3c"]
	switch {
	case mdn && !w3c:
		return `host=="developer.mozilla.org"`
	case w3c && !mdn:
		return `host=="www.w3.org" OR host=="drafts.csswg.org"`
	case (mdn && w3c) || strings.HasPrefix(query, "css position ") || strings.HasPrefix(query, "css position:"):
		return `host=="developer.mozilla.org" OR host=="www.w3.org" OR host=="drafts.csswg.org"`
	default:
		return ""
	}
}

func knownDocumentation(link string) bool {
	u, err := url.Parse(link)
	if err != nil {
		return false
	}
	switch strings.TrimSuffix(strings.ToLower(u.Hostname()), ".") {
	case "docs.python.org", "developer.mozilla.org", "docs.rust-lang.org", "html.spec.whatwg.org", "dom.spec.whatwg.org":
		return true
	case "www.w3.org":
		return strings.HasPrefix(u.Path, "/TR/")
	case "drafts.csswg.org":
		return true
	case "go.dev":
		return strings.HasPrefix(u.Path, "/doc/") || strings.HasPrefix(u.Path, "/ref/")
	case "pkg.go.dev":
		pkg, _, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
		return pkg != "" && !strings.Contains(pkg, ".")
	case "sqlite.org", "www.sqlite.org":
		return !strings.HasPrefix(u.Path, "/forum")
	default:
		return false
	}
}

func rankSources(sources []Source, terms map[string]struct{}, preferOfficial bool) {
	if len(terms) == 0 {
		return
	}
	type rankedSource struct {
		source   Source
		score    int
		relevant bool
		docs     bool
	}
	ranked := make([]rankedSource, len(sources))
	for i, source := range sources {
		score, relevant := sourceRelevance(source, terms)
		ranked[i] = rankedSource{source, score, relevant, preferOfficial && relevant && knownDocumentation(source.URL)}
	}
	slices.SortStableFunc(ranked, func(a, b rankedSource) int {
		if a.relevant != b.relevant {
			if a.relevant {
				return -1
			}
			return 1
		}
		if a.docs != b.docs {
			if a.docs {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.score, a.score)
	})
	for i, item := range ranked {
		sources[i] = item.source
	}
}
