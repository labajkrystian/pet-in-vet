// Package apigen holds the Go server types generated from openapi/openapi.yaml.
//
// Do not edit api.gen.go by hand: change the contract and run `make gen`.
package apigen

//go:generate go tool oapi-codegen -config oapi-codegen.yaml ../../../openapi/openapi.yaml
