package server_test

import (
	"net/http"
	"testing"

	"alur.work/v2/internal/platform/config"
)

func hstsOf(t *testing.T, env string) string {
	configure = func(c *config.Config) { c.Env = env }
	t.Cleanup(func() { configure = nil })
	e, _, _ := setup(t)
	res, err := http.Get(e.srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.Header.Get("Strict-Transport-Security")
}

func TestProductionTellsBrowsersToUseOnlyHTTPSAndOtherEnvironmentsDoNot(t *testing.T) {
	if v := hstsOf(t, config.EnvProduction); v != "max-age=31536000" {
		t.Errorf("production: %q", v)
	}
	if v := hstsOf(t, config.EnvTest); v != "" {
		t.Errorf("test: %q", v)
	}
}
