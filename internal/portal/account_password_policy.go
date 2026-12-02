package portal

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/pmezard/go-difflib/difflib"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

//go:embed passworddata/common-passwords.txt.gz
var commonPasswordData []byte

var commonAccountPasswords = sync.OnceValues(func() (map[string]struct{}, error) {
	reader, err := gzip.NewReader(bytes.NewReader(commonPasswordData))
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	words := make(map[string]struct{})
	lines := bufio.NewScanner(reader)
	for lines.Scan() {
		words[trimAccountPassword(lines.Text())] = struct{}{}
	}
	return words, lines.Err()
})

func trimAccountPassword(value string) string {
	return strings.TrimFunc(value, func(r rune) bool {
		return unicode.IsSpace(r) || r >= '\u001c' && r <= '\u001f'
	})
}

func appendNewPasswordErrors(issues []accountFieldError, password, email string, invalid bool) ([]accountFieldError, error) {
	switch {
	case invalid:
		return append(issues, accountFieldError{"invalid", "Enter a valid password.", "password"}), nil
	case password == "":
		return append(issues, accountFieldError{"required", "This field is required.", "password"}), nil
	case strings.ContainsRune(password, 0):
		return append(issues, accountFieldError{"null_characters_not_allowed", "Null characters are not allowed.", "password"}), nil
	case len(password) > maxBrowserPasswordBytes:
		return append(issues, accountFieldError{"max_length", "This password must be at most 4096 bytes.", "password"}), nil
	}
	common, err := commonAccountPasswords()
	if err != nil {
		return nil, err
	}
	return appendPasswordPolicyErrors(issues, password, email, "password", common), nil
}

func appendPasswordPolicyErrors(issues []accountFieldError, password, email, field string, common map[string]struct{}) []accountFieldError {
	lower := cases.Lower(language.Und)
	lowered := lower.String(password)
	if similarAccountPassword(lowered, lower.String(email)) {
		issues = append(issues, accountFieldError{"password_too_similar", "The password is too similar to the username.", field})
	}
	if utf8.RuneCountInString(password) < 8 {
		issues = append(issues, accountFieldError{"password_too_short", "This password is too short. It must contain at least 8 characters.", field})
	}
	if _, exists := common[lowered]; exists {
		issues = append(issues, accountFieldError{"password_too_common", "This password is too common.", field})
	}
	if strings.IndexFunc(password, func(r rune) bool {
		return !unicode.IsDigit(r) && !unicode.Is(passwordNonDecimalDigits, r)
	}) < 0 {
		issues = append(issues, accountFieldError{"password_entirely_numeric", "This password is entirely numeric.", field})
	}
	return issues
}

func similarAccountPassword(password, email string) bool {
	parts := strings.FieldsFunc(email, func(r rune) bool {
		return r != '_' && !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
	candidate := strings.Split(password, "")
	for _, part := range append(parts, email) {
		attribute := strings.Split(part, "")
		maximumRatio := 2 * float64(min(len(candidate), len(attribute))) / float64(len(candidate)+len(attribute))
		if maximumRatio >= 0.7 && difflib.NewMatcher(candidate, attribute).Ratio() >= 0.7 {
			return true
		}
	}
	return false
}

// Python's Unicode digit classification also includes these nondecimal characters.
var passwordNonDecimalDigits = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x00b2, Hi: 0x00b3, Stride: 1}, {Lo: 0x00b9, Hi: 0x00b9, Stride: 1},
		{Lo: 0x1369, Hi: 0x1371, Stride: 1}, {Lo: 0x19da, Hi: 0x19da, Stride: 1},
		{Lo: 0x2070, Hi: 0x2070, Stride: 1}, {Lo: 0x2074, Hi: 0x2079, Stride: 1},
		{Lo: 0x2080, Hi: 0x2089, Stride: 1}, {Lo: 0x2460, Hi: 0x2468, Stride: 1},
		{Lo: 0x2474, Hi: 0x247c, Stride: 1}, {Lo: 0x2488, Hi: 0x2490, Stride: 1},
		{Lo: 0x24ea, Hi: 0x24ea, Stride: 1}, {Lo: 0x24f5, Hi: 0x24fd, Stride: 1},
		{Lo: 0x24ff, Hi: 0x24ff, Stride: 1}, {Lo: 0x2776, Hi: 0x277e, Stride: 1},
		{Lo: 0x2780, Hi: 0x2788, Stride: 1}, {Lo: 0x278a, Hi: 0x2792, Stride: 1},
	},
	R32: []unicode.Range32{
		{Lo: 0x10a40, Hi: 0x10a43, Stride: 1}, {Lo: 0x10e60, Hi: 0x10e68, Stride: 1},
		{Lo: 0x11052, Hi: 0x1105a, Stride: 1}, {Lo: 0x1f100, Hi: 0x1f10a, Stride: 1},
	},
}
