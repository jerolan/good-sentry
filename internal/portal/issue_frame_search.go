package portal

import (
	"net/url"
	"strings"
)

// Index up to three basenames per stack, five across the first two stacks.
func (item event) frameSearchText(title string) string {
	parts := []string{title}
	stacks := 0
	for i := 0; i <= len(item.causes) && stacks < 2; i++ {
		frames := item.Frames
		if i < len(item.causes) {
			frames = item.causes[i].Stacktrace.Frames
		}
		start := len(parts)
		for j := len(frames) - 1; j >= 0 && len(parts)-start < 3 && len(parts) < 6; j-- {
			filename := frames[j].Filename
			filename = filename[strings.LastIndexByte(filename, '/')+1:]
			if filename == "" {
				continue
			}
			if chars := []rune(filename); len(chars) > 100 {
				filename = string(chars[:100])
			}
			parts = append(parts, filename)
		}
		if len(parts) > start {
			stacks++
		}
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
	text := item.frameSearchText(title)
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
