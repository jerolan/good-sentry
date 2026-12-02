package portal

import (
	"crypto/md5"
	"encoding/hex"
	"strconv"
	"strings"
)

type issueGroupingHints struct {
	Default       bool
	Location      string
	locationField string
	Frames        []frame
}

func glitchTipDefaultErrorGrouping(item event) (title, location, key string) {
	firstLine := item.Message
	if end := strings.IndexAny(firstLine, "\r\n\v\f\x1c\x1d\x1e\u0085\u2028\u2029"); end >= 0 {
		firstLine = firstLine[:end]
	}
	title = shortenReferenceText(item.Type+": "+firstLine, 100)
	location = item.Grouping.Location
	if location == "" {
		location = glitchTipStackLocation(item.Grouping.Frames)
	}
	location = shortenReferenceText(location, 200)
	// This digest is the pinned schema's issue identifier, never a credential.
	digest := md5.Sum([]byte(title + location + strconv.Itoa(glitchTipV7Error)))
	return title, location, hex.EncodeToString(digest[:])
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
