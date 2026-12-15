package portal

import "slices"

func (policy EventScrubPolicy) eventFrames(item event) event {
	if !policy.enabled {
		return item
	}
	item.Frames = policy.scrubFrames(item.Frames)
	item.causes = slices.Clone(item.causes)
	for i := range item.causes {
		trace := &item.causes[i].Stacktrace
		trace.Frames = policy.scrubFrames(trace.Frames)
	}
	item.Grouping.Frames = policy.scrubFrames(item.Grouping.Frames)
	return item
}

func (policy EventScrubPolicy) scrubFrames(frames []frame) []frame {
	result := slices.Clone(frames)
	for i := range result {
		current := &result[i]
		current.Function = policy.scrubStringField("function", current.Function)
		current.Filename = policy.scrubStringField("filename", current.Filename)
		current.AbsPath = policy.scrubStringField("abs_path", current.AbsPath)
		current.Module = policy.scrubStringField("module", current.Module)
		if policy.enabled && len(current.Variables) > 0 {
			if policy.sensitiveKey("vars") {
				current.Variables = nil
			} else {
				current.Variables = policy.scrubDetail(current.Variables)
			}
		}
		current.source = policy.scrubSource(current.source)
	}
	return result
}
