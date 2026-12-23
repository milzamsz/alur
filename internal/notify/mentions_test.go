package notify

import (
	"reflect"
	"testing"
)

func TestMentionsFindsAddressesWrittenAfterAnAt(t *testing.T) {
	for body, want := range map[string][]string{
		"hello":                        nil,
		"ping @ada@example.com please": {"ada@example.com"},
		"@Ada@Example.COM and again @ada@example.com":   {"ada@example.com"},
		"@ada@example.com, @bob.k+x@sub.example.co.id.": {"ada@example.com", "bob.k+x@sub.example.co.id"},
		"mail me at ada@example.com":                    nil, // no @ in front: an address, not a mention
		"@nobody":                                       nil,
		"(@ada@example.com)":                            {"ada@example.com"},
	} {
		if got := Mentions(body); !reflect.DeepEqual(got, want) {
			t.Errorf("Mentions(%q) = %v, want %v", body, got, want)
		}
	}
}
