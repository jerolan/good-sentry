package main

import "testing"

func TestSocialRegistration(t *testing.T) {
	for _, tc := range []struct {
		value                       string
		registration, want, invalid bool
	}{
		{"", false, false, false}, {"", true, true, false},
		{"false", true, false, false}, {"true", false, true, false}, {"invalid", true, false, true},
	} {
		t.Setenv("ENABLE_SOCIAL_APPS_USER_REGISTRATION", tc.value)
		got, err := socialRegistration(tc.registration)
		if got != tc.want || (err != nil) != tc.invalid {
			t.Errorf("social registration %q with password registration %t: got %t, %v", tc.value, tc.registration, got, err)
		}
	}
}
