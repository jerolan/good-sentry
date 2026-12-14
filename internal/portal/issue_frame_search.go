package portal

import "strings"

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

// Use the scrubbed SDK transaction, not a fallback derived from a URL or stack.
func (item event) issueSearchText(title string) string {
	text := eventFrameSearchText(title, item.Frames)
	if item.Grouping.locationField != "transaction" || item.Grouping.Location == "" {
		return text
	}
	transaction := []rune(item.Grouping.Location)
	if len(transaction) > 250 {
		transaction = transaction[:250]
	}
	return text + " " + string(transaction)
}
