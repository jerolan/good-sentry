package portal

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSecurityKeyPromptRenders(t *testing.T) {
	response := httptest.NewRecorder()
	showSecurityKeySignIn(response, true)
	if response.Code != http.StatusOK ||
		!strings.Contains(response.Body.String(), "Use security key") ||
		!strings.Contains(response.Body.String(), "Use a backup code") ||
		!strings.Contains(response.Header().Get("Content-Security-Policy"), "connect-src 'self'") {
		t.Fatal("security key sign-in prompt did not render its protected action")
	}
}
