package portal

import (
	"fmt"
	"strings"
)

func (item event) StackText() string {
	var out strings.Builder
	writeException := func(kind, message string, frames []frame) {
		if out.Len() > 0 {
			out.WriteString("\n\n")
		}
		out.WriteString(kind)
		if message != "" {
			if kind != "" {
				out.WriteString(": ")
			}
			out.WriteString(message)
		}
		for i := len(frames) - 1; i >= 0; i-- {
			f := frames[i]
			out.WriteString("\n  ")
			switch {
			case f.Filename != "":
				fmt.Fprintf(&out, "File %q", f.Filename)
			case f.Module != "":
				fmt.Fprintf(&out, "Module %q", f.Module)
			default:
				out.WriteString("?")
			}
			if f.Line > 0 {
				fmt.Fprintf(&out, ", line %d", f.Line)
			}
			if f.Column > 0 {
				fmt.Fprintf(&out, ", col %d", f.Column)
			}
			if f.Function != "" {
				out.WriteString(", in " + f.Function)
			}
		}
	}
	for _, cause := range item.causes {
		writeException(cause.Type, cause.Value, cause.Stacktrace.Frames)
	}
	writeException(item.Type, item.Message, item.Frames)
	return out.String()
}
