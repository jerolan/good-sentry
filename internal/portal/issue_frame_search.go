package portal

import (
	"net/url"
	"strings"
)

// Index up to three nonempty filenames from a single stack.
func eventFrameSearchText(title string, frames []frame) string {
	parts := make([]string, 1, 4)
	parts[0] = title
	for i := len(frames) - 1; i >= 0 && len(parts) < 4; i-- {
		filename := frames[i].Filename
		filename = filename[strings.LastIndexByte(filename, '/')+1:]
		if filename == "" {
			continue
		}
		if chars := []rune(filename); len(chars) > 100 {
			filename = string(chars[:100])
		}
		parts = append(parts, filename)
	}
	return strings.Join(parts, " ")
}

// Retain only the origin and path, independently of the grouping fallback.
func issueSearchURL(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" {
		return ""
	}
	origin := u.Host
	if origin != "" && u.Scheme != "" {
		origin = u.Scheme + "://" + origin
	}
	return origin + u.EscapedPath()
}

func (item event) issueSearchText(title string) string {
	text := eventFrameSearchText(title, item.Frames)
	parts := []string{item.searchURL}
	if item.Grouping.locationField == "transaction" {
		parts = append(parts, item.Grouping.Location)
	}
	for _, part := range parts {
		if part == "" {
			continue
		}
		runes := []rune(part)
		if len(runes) > 250 {
			runes = runes[:250]
		}
		text += " " + string(runes)
	}
	return text
}
