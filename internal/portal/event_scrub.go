package portal

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
)

// EventScrubPolicy applies the configured scrubbing policy before event storage.
type EventScrubPolicy struct {
	enabled     bool
	aggressive  bool
	cardNumbers bool
	privateKeys bool
	emails      bool
	placeholder string
	wholeKeys   map[string]bool
	keyTokens   map[string]bool
	safeKeys    map[string]bool
}

// When a stored project policy cannot be interpreted, redact the captured text
// while preserving the structural values required by the shared schema.
var fallbackEventPolicy = EventScrubPolicy{
	enabled: true, placeholder: "[Filtered]",
	wholeKeys: tagKeySet([]string{
		"blocked_uri", "document_uri", "effective_directive", "original_policy", "script_sample",
		"function", "filename", "module", "vars",
	}),
}

var (
	tagPEM   = regexp.MustCompile(`(?s)-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----.*?-----END (?:[A-Z0-9]+ )*PRIVATE KEY-----`)
	tagCard  = regexp.MustCompile(`\b[0-9](?:[ -]*[0-9]){12,18}\b`)
	tagEmail = regexp.MustCompile(`[\pL\pN_][\pL\pN_.+\-]*@[\pL\pN_\-]+\.[\pL\pN_.\-]*[\pL\pN_]`)
)

// ParseEventScrubPolicy reads a complete policy. An unset policy disables scrubbing.
func ParseEventScrubPolicy(raw string) (EventScrubPolicy, error) {
	if len(strings.TrimSpace(raw)) == 0 {
		return EventScrubPolicy{}, nil
	}
	settings := struct {
		Enabled        bool     `json:"enabled"`
		Defaults       bool     `json:"scrub_defaults"`
		Aggressive     bool     `json:"aggressive_key_match"`
		CardNumbers    bool     `json:"scrub_credit_cards"`
		PrivateKeys    bool     `json:"scrub_private_keys"`
		Emails         bool     `json:"scrub_emails"`
		Placeholder    string   `json:"placeholder"`
		AdditionalKeys []string `json:"sensitive_keys"`
		SafeKeys       []string `json:"safe_keys"`
	}{Defaults: true, CardNumbers: true, PrivateKeys: true, Placeholder: "[Filtered]"}
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return EventScrubPolicy{}, err
	}
	policy := EventScrubPolicy{
		enabled: settings.Enabled, aggressive: settings.Aggressive, cardNumbers: settings.CardNumbers,
		privateKeys: settings.PrivateKeys, emails: settings.Emails, placeholder: settings.Placeholder,
		wholeKeys: tagKeySet(settings.AdditionalKeys), safeKeys: tagKeySet(settings.SafeKeys), keyTokens: make(map[string]bool),
	}
	if settings.Defaults {
		for _, key := range []string{
			"apikey", "xapikey", "authorization", "csrftoken", "xcsrftoken",
			"sessionid", "setcookie", "connectsid", "aiohttpsession", "mysqlpwd",
			"xforwardedfor", "privatekey", "creditcard", "cardnumber", "socialsecurity",
		} {
			policy.wholeKeys[key] = true
		}
		policy.keyTokens = tagKeySet([]string{
			"password", "passwd", "passphrase", "pwd", "pin", "secret", "auth", "bearer", "credentials",
			"token", "session", "cookie", "csrf", "xsrf", "ssn", "cvv", "cvc",
		})
	}
	return policy, nil
}

func tagKeySet(keys []string) map[string]bool {
	result := make(map[string]bool, len(keys))
	for _, key := range keys {
		if normalized := normalizeTagKey(key); normalized != "" {
			result[normalized] = true
		}
	}
	return result
}

func tagKeySeparator(ch rune) bool {
	return unicode.IsSpace(ch) || ch == '-' || ch == '_' || ch == '.'
}

func normalizeTagKey(key string) string {
	return strings.Map(func(ch rune) rune {
		if tagKeySeparator(ch) || ch == 0 {
			return -1
		}
		return unicode.ToLower(ch)
	}, key)
}

func splitTagKey(key string) []string {
	var tokens []string
	for _, segment := range strings.FieldsFunc(key, tagKeySeparator) {
		letters := []rune(segment)
		start := 0
		for i := 1; i < len(letters); i++ {
			if !unicode.IsUpper(letters[i]) {
				continue
			}
			previous := letters[i-1]
			nextLower := i+1 < len(letters) && unicode.IsLower(letters[i+1])
			if unicode.IsLower(previous) || unicode.IsDigit(previous) || (unicode.IsUpper(previous) && nextLower) {
				tokens = append(tokens, strings.ToLower(string(letters[start:i])))
				start = i
			}
		}
		tokens = append(tokens, strings.ToLower(string(letters[start:])))
	}
	return tokens
}

func containsTagKey(key string, keys map[string]bool) bool {
	for token := range keys {
		if strings.Contains(key, token) {
			return true
		}
	}
	return false
}

func (policy EventScrubPolicy) sensitiveKey(key string) bool {
	key = strings.ReplaceAll(key, "\x00", "")
	normalized := normalizeTagKey(key)
	if policy.aggressive {
		return !containsTagKey(normalized, policy.safeKeys) &&
			(containsTagKey(normalized, policy.wholeKeys) || containsTagKey(normalized, policy.keyTokens))
	}
	if policy.safeKeys[normalized] {
		return false
	}
	if policy.wholeKeys[normalized] {
		return true
	}
	tokens := splitTagKey(key)
	for _, token := range tokens {
		if policy.safeKeys[token] {
			return false
		}
	}
	for _, token := range tokens {
		if policy.keyTokens[token] {
			return true
		}
	}
	return false
}

func (policy EventScrubPolicy) scrubStringField(key, value string) string {
	if !policy.enabled {
		return value
	}
	if policy.sensitiveKey(key) {
		return policy.placeholder
	}
	return policy.scrubText(value)
}

func (policy EventScrubPolicy) scrubText(value string) string {
	if policy.privateKeys {
		value = tagPEM.ReplaceAllStringFunc(value, func(string) string { return policy.placeholder })
	}
	if policy.cardNumbers {
		value = tagCard.ReplaceAllStringFunc(value, func(candidate string) string {
			if meetsCardChecksum(candidate) {
				return policy.placeholder
			}
			return candidate
		})
	}
	if policy.emails {
		value = tagEmail.ReplaceAllStringFunc(value, func(string) string { return policy.placeholder })
	}
	return value
}

func meetsCardChecksum(value string) bool {
	sum := 0
	double := false
	for i := len(value) - 1; i >= 0; i-- {
		if value[i] < '0' || value[i] > '9' {
			continue
		}
		digit := int(value[i] - '0')
		if double {
			digit *= 2
			if digit > 9 {
				digit -= 9
			}
		}
		sum += digit
		double = !double
	}
	return sum%10 == 0
}
