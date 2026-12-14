package portal

import "testing"

func TestMappedFunction(t *testing.T) {
	const code = "export function checkout(): never {\n  const marker = 'order';\n  throw new Error(marker);\n}\nrun();"
	for _, test := range []struct {
		source string
		line   int
		want   string
	}{
		{code, 3, "checkout"},
		{code, 5, ""},
		{"", 1, ""},
		{code, 8, ""},
		{"function wrong() {\n const nested = () => {\n fail();\n }\n}", 3, ""},
		{"// function wrong() {\nfail();", 2, ""},
		{"function wrong() {\n return () => fail();\n}", 2, ""},
	} {
		if got := originalFunctionName(test.source, test.line); got != test.want {
			t.Errorf("line %d of %q: got %q, want %q", test.line, test.source, got, test.want)
		}
	}
}
