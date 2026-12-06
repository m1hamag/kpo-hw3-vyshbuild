package gateway

import (
	_ "embed"
	"net/http"
)

//go:embed docs/openapi.yaml
var openAPI []byte

//go:embed docs/swagger.html
var swagger []byte

func serveDocs(mux *http.ServeMux) {
	mux.HandleFunc("GET /openapi.yaml", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
		_, _ = w.Write(openAPI)
	})
	mux.HandleFunc("GET /swagger", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(swagger)
	})
}
