package apigen

import (
	"encoding/json"
	"testing"
)

// The generated Problem type must serialise to RFC 9457 problem details and omit empty optional members.
func TestProblemJSON(t *testing.T) {
	detail := "name is required"
	p := Problem{
		Type:   "about:blank",
		Title:  "Validation failed",
		Status: 422,
		Detail: &detail,
		Errors: &[]FieldError{{Field: "name", Message: "is required"}},
	}
	got, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"detail":"name is required","errors":[{"field":"name","message":"is required"}],"status":422,"title":"Validation failed","type":"about:blank"}`
	if string(got) != want {
		t.Fatalf("Problem JSON\n got: %s\nwant: %s", got, want)
	}

	minimal, err := json.Marshal(Problem{Type: "about:blank", Title: "Not Found", Status: 404})
	if err != nil {
		t.Fatal(err)
	}
	if string(minimal) != `{"status":404,"title":"Not Found","type":"about:blank"}` {
		t.Fatalf("optional members must be omitted, got %s", minimal)
	}
}

// The embedded spec is the contract the server was generated from: it must parse and carry the shared building blocks.
func TestEmbeddedSpec(t *testing.T) {
	spec, err := GetSwagger()
	if err != nil {
		t.Fatalf("embedded spec does not load: %v", err)
	}
	if err := spec.Validate(t.Context()); err != nil {
		t.Fatalf("embedded spec is invalid: %v", err)
	}
	if s := spec.Components.SecuritySchemes["bearerAuth"]; s == nil || s.Value.Scheme != "bearer" || s.Value.BearerFormat != "JWT" {
		t.Fatal("bearerAuth JWT security scheme is missing")
	}
	if len(spec.Security) == 0 || spec.Security[0]["bearerAuth"] == nil {
		t.Fatal("bearerAuth must be the default security requirement")
	}
	for _, name := range []string{"Problem", "FieldError", "PageInfo"} {
		if spec.Components.Schemas[name] == nil {
			t.Errorf("schema %s is missing", name)
		}
	}
	for _, name := range []string{"Cursor", "Limit"} {
		if spec.Components.Parameters[name] == nil {
			t.Errorf("pagination parameter %s is missing", name)
		}
	}
	for name, r := range spec.Components.Responses {
		if r.Value.Content.Get("application/problem+json") == nil {
			t.Errorf("error response %s must be application/problem+json", name)
		}
	}
}
