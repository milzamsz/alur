// Command brunogen writes the Bruno collection in api/bruno from api/openapi.yaml. Run it with `make bruno`.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/getkin/kin-openapi/openapi3"

	"alur.work/v2/internal/brunogen"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "brunogen:", err)
		os.Exit(1)
	}
}

func run() error {
	doc, err := openapi3.NewLoader().LoadFromFile("api/openapi.yaml")
	if err != nil {
		return err
	}
	files, err := brunogen.Generate(doc)
	if err != nil {
		return err
	}
	// start clean, so a removed operation does not leave its request behind
	if err := os.RemoveAll("api/bruno"); err != nil {
		return err
	}
	for name, content := range files {
		path := filepath.Join("api/bruno", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			return err
		}
	}
	fmt.Printf("wrote %d files to api/bruno\n", len(files))
	return nil
}
