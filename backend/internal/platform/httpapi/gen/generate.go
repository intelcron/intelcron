// Package gen holds the server interfaces and types generated from docs/api/openapi.bundled.yaml
// (ADR-0009). Never edit gen.go; change the spec and run `task generate`.
package gen

//go:generate go tool -modfile=../../../../go.tool.mod oapi-codegen -config oapi-codegen.yaml ../../../../../docs/api/openapi.bundled.yaml
