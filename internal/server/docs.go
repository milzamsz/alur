package server

import (
	"net/http"

	"alur.work/v2/api"
)

// The API reference page is Scalar, loaded from a CDN at a pinned version and checked against its hash: if
// the file at that address ever changes, the browser refuses to run it. Update the version and the hash
// together; `make docs-pin` checks that the file at the pinned address still has the hash below.
const (
	scalarVersion = "1.85.0"
	scalarURL     = "https://cdn.jsdelivr.net/npm/@scalar/api-reference@" + scalarVersion + "/dist/browser/standalone.js"
	scalarSRI     = "sha384-AFQZ3EtrUL5WZ6bmH4IJDGTnipFpTk1ot4TwMFuHfnV6KGSF31Q2aXGNuyhu0nNZ"
)

// docsPage has no script of its own: Scalar starts itself from the data attributes of its tag.
const docsPage = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Alur API reference</title>
</head>
<body>
<script id="api-reference" data-url="/api/openapi.yaml" src="` + scalarURL + `" integrity="` + scalarSRI + `" crossorigin="anonymous"></script>
</body>
</html>
`

// docsCSP lets the page run that one script from that one place and nothing else. The page makes one request
// of its own, for the contract, to this server.
const docsCSP = "default-src 'none'; script-src https://cdn.jsdelivr.net; style-src 'unsafe-inline' https://cdn.jsdelivr.net; " +
	"img-src 'self' data: https:; font-src 'self' data: https://cdn.jsdelivr.net https://fonts.scalar.com; connect-src 'self'; " +
	"frame-ancestors 'none'; base-uri 'none'; form-action 'none'"

// mountDocs publishes the contract and the reference page. Neither needs a sign-in: the contract describes the
// API, it holds no data, and the endpoints it lists still ask for credentials.
func mountDocs(r interface {
	Get(pattern string, h http.HandlerFunc)
}) {
	r.Get("/api/openapi.yaml", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(api.OpenAPI)
	})
	r.Get("/api/docs", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", docsCSP)
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write([]byte(docsPage))
	})
}
