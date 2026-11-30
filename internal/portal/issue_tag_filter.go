package portal

import (
	"net/url"
	"strings"
	"unicode/utf8"
)

type issueTagFilter struct {
	Key      string
	Value    string
	ClearURL string
}

func parseIssueTagFilter(projectPath string, filters url.Values) (issueTagFilter, bool) {
	key, value := filters.Get("tag_key"), filters.Get("tag_value")
	if key == "" && !filters.Has("tag_value") {
		return issueTagFilter{}, true
	}
	if key == "" || !filters.Has("tag_value") || !validIssueTagFilterPart(key) || !validIssueTagFilterPart(value) {
		return issueTagFilter{}, false
	}
	remaining := url.Values{}
	for _, name := range []string{"environment", "status", "sort", "query"} {
		if retained := filters.Get(name); retained != "" {
			remaining.Set(name, retained)
		}
	}
	clearURL := projectPath
	if query := remaining.Encode(); query != "" {
		clearURL += "?" + query
	}
	return issueTagFilter{Key: key, Value: value, ClearURL: clearURL}, true
}

func validIssueTagFilterPart(value string) bool {
	return utf8.ValidString(value) && utf8.RuneCountInString(value) <= 255 && !strings.ContainsRune(value, 0)
}
