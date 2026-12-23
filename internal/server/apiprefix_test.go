package server_test

import "testing"

func TestTheApiPrefixIsNeverTheAppShell(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	for _, p := range []string{"/api", "/api/", "/api/nothing", "/api/v2/nothing"} {
		code, body := ada.do("GET", p, nil, nil)
		if code != 404 || body["error"] == nil {
			t.Errorf("%s = %d %v, want the JSON not_found envelope", p, code, body)
		}
	}
}
