package portal

import "slices"

func (policy EventScrubPolicy) eventFrames(item event) event {
	if !policy.enabled {
		return item
	}
	item.Frames = policy.scrubFrames(item.Frames)
	item.GoGrouping.Frames = policy.scrubFrames(item.GoGrouping.Frames)
	return item
}

func (policy EventScrubPolicy) scrubFrames(frames []frame) []frame {
	result := slices.Clone(frames)
	for i := range result {
		current := &result[i]
		current.Function = policy.scrubStringField("function", current.Function)
		current.Filename = policy.scrubStringField("filename", current.Filename)
		current.Module = policy.scrubStringField("module", current.Module)
	}
	return result
}
