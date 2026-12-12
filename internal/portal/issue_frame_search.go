package portal

import "strings"

// GlitchTip v7 indexes up to three nonempty filenames from a single stack.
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
