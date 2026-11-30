package portal

var fallbackCSPPolicy = EventScrubPolicy{
	enabled: true, placeholder: "[Filtered]",
	wholeKeys: tagKeySet([]string{
		"blocked_uri", "document_uri", "effective_directive", "original_policy", "script_sample",
	}),
}

func (policy EventScrubPolicy) eventCSP(item event) event {
	if !policy.enabled || item.CSP == nil {
		return item
	}
	report := *item.CSP
	report.BlockedURI = policy.scrubStringField("blocked_uri", report.BlockedURI)
	report.DocumentURI = policy.scrubStringField("document_uri", report.DocumentURI)
	report.EffectiveDirective = policy.scrubStringField("effective_directive", report.EffectiveDirective)
	report.OriginalPolicy = policy.scrubOptionalCSPText("original_policy", report.OriginalPolicy)
	report.ScriptSample = policy.scrubOptionalCSPText("script_sample", report.ScriptSample)
	item.Message = report.title()
	item.CSP = &report
	return item
}

func (policy EventScrubPolicy) scrubOptionalCSPText(key string, value *string) *string {
	if value == nil {
		if policy.sensitiveKey(key) {
			return &policy.placeholder
		}
		return nil
	}
	scrubbed := policy.scrubStringField(key, *value)
	return &scrubbed
}
