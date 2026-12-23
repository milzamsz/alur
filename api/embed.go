// Package api carries the OpenAPI contract inside the binary, so the server can publish exactly the
// contract its tests were checked against.
package api

import _ "embed"

// OpenAPI is api/openapi.yaml.
//
//go:embed openapi.yaml
var OpenAPI []byte
