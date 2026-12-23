package auth

import "testing"

func TestASecondFactorIsReadFromTheClaimTheOperatorNamed(t *testing.T) {
	for name, c := range map[string]struct {
		claims map[string]any
		claim  string
		want   bool
	}{
		"amr says mfa":               {map[string]any{"amr": []any{"mfa"}}, "", true},
		"amr names two methods":      {map[string]any{"amr": []any{"pwd", "otp"}}, "amr", true},
		"amr names one method":       {map[string]any{"amr": []any{"pwd"}}, "", false},
		"amr names one method twice": {map[string]any{"amr": []any{"pwd", "pwd"}}, "", false},
		"no amr":                     {map[string]any{}, "", false},
		"amr of the wrong type":      {map[string]any{"amr": "mfa"}, "", false},
		"a named claim, filled":      {map[string]any{"preferredMfaType": "app"}, "preferredMfaType", true},
		"a named claim, empty":       {map[string]any{"preferredMfaType": ""}, "preferredMfaType", false},
		"a named claim, absent":      {map[string]any{}, "preferredMfaType", false},
		"a named claim, true":        {map[string]any{"mfa": true}, "mfa", true},
		"a named claim, false":       {map[string]any{"mfa": false}, "mfa", false},
		"a named claim, a list":      {map[string]any{"factors": []any{"totp"}}, "factors", true},
		"a named claim ignores amr":  {map[string]any{"amr": []any{"mfa"}}, "preferredMfaType", false},
	} {
		if got := usedASecondFactor(c.claims, c.claim); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
