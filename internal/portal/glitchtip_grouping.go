package portal

import (
	"crypto/md5"
	"encoding/hex"
	"io"
	"strconv"
	"strings"
)

type issueGroupingHints struct {
	fingerprint   []string
	UseReference  bool
	Location      string
	locationField string
	requestURL    string
	Frames        []frame
}

func glitchTipErrorGrouping(item event) (title, location, key string) {
	firstLine := item.Message
	if end := strings.IndexAny(firstLine, "\r\n\v\f\x1c\x1d\x1e\u0085\u2028\u2029"); end >= 0 {
		firstLine = firstLine[:end]
	}
	title = shortenReferenceText(item.Type+": "+firstLine, 100)
	location = item.Grouping.Location
	if location == "" {
		location = glitchTipStackLocation(item.Grouping.Frames)
	}
	if location == "" {
		location = item.Grouping.requestURL
	}
	location = shortenReferenceText(location, 200)
	defaultKey := title + location + strconv.Itoa(glitchTipV7Error)
	// Stream the components to keep default-placeholder expansion out of a temporary buffer.
	digest := md5.New()
	if len(item.Grouping.fingerprint) == 0 {
		_, _ = io.WriteString(digest, defaultKey)
	}
	for _, part := range item.Grouping.fingerprint {
		if part == "{{ default }}" {
			part = defaultKey
		}
		_, _ = io.WriteString(digest, part)
	}
	return title, location, hex.EncodeToString(digest.Sum(nil))
}

func glitchTipStackLocation(frames []frame) string {
	var fallback string
	var haveFallback bool
	for index := len(frames) - 1; index >= 0; index-- {
		frame := frames[index]
		file := frame.Module
		if file == "" {
			file = frame.Filename
		}
		name := frame.Function
		if name == "" {
			name = "?"
		}
		location := ""
		if file != "" {
			location = file + " in " + name
		}
		if frame.InApp {
			if location != "" {
				return location
			}
		} else if !haveFallback {
			haveFallback = true
			fallback = location
		}
	}
	return fallback
}

func shortenReferenceText(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit-1]) + "…"
}
