package schema_test

import (
	"testing"

	"github.com/smedijan/helm-values-docs/internal/schema"
)

func TestParseSchema(t *testing.T) {
	model, err := schema.Parse([]byte(`{
		"type":"object",
		"required":["replicas"],
		"properties":{
			"replicas":{"type":"integer","default":1,"minimum":1},
			"image":{"type":"object","properties":{"tag":{"type":"string"}}},
			"choice":{"oneOf":[{"type":"string"}]}
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if !model.Required["replicas"] || model.Properties["replicas"].Default != float64(1) {
		t.Fatalf("schema was not decoded: %#v", model)
	}
	if got := model.PropertyNames(); len(got) != 3 || got[0] != "choice" || got[1] != "image" || got[2] != "replicas" {
		t.Fatalf("property order = %v", got)
	}
	if len(model.Properties["choice"].Unsupported) != 0 || len(model.Properties["choice"].OneOf) != 1 {
		t.Fatalf("oneOf was not parsed as a supported construct: %#v", model.Properties["choice"])
	}
}

func TestParseRejectsInvalidSchema(t *testing.T) {
	if _, err := schema.Parse([]byte(`{"type":`)); err == nil {
		t.Fatal("Parse accepted malformed JSON")
	}
}

func TestParsePreservesOptionalSchemaDetails(t *testing.T) {
	model, err := schema.Parse([]byte(`{
		"description":"A chart setting",
		"enum":["small","large"],
		"examples":["small"],
		"items":{"type":"string","description":"An entry"}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if model.Description != "A chart setting" || len(model.Enum) != 2 || model.Enum[0] != "small" || len(model.Examples) != 1 || model.Examples[0] != "small" {
		t.Fatalf("optional schema details were not preserved: %#v", model)
	}
	if model.Items == nil || len(model.Items.Types) != 1 || model.Items.Types[0] != "string" || model.Items.Description != "An entry" {
		t.Fatalf("item schema was not preserved: %#v", model.Items)
	}
}

func TestParseRejectsInvalidOptionalSchemaDetails(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
	}{
		{name: "description must be a string", data: `{"description":false}`},
		{name: "enum must be an array", data: `{"enum":"small"}`},
		{name: "examples must be an array", data: `{"examples":{}}`},
		{name: "items must be an object", data: `{"items":[]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := schema.Parse([]byte(tc.data)); err == nil {
				t.Fatalf("Parse(%s) accepted invalid input", tc.data)
			}
		})
	}
}

func TestParseSupportsAdditionalPropertiesAndLocalReferences(t *testing.T) {
	model, err := schema.Parse([]byte(`{
		"properties": {
			"mounts": {"type":"object", "additionalProperties":{"$ref":"#/definitions/mount"}},
			"labels": {"type":"object", "additionalProperties":true}
		},
		"definitions": {"mount":{"title":"Mount", "type":"object", "properties":{"path":{"type":"string"}}}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	mounts := model.Properties["mounts"]
	if mounts.AdditionalSchema == nil || mounts.AdditionalSchema.Title != "Mount" || mounts.AdditionalSchema.Properties["path"] == nil {
		t.Fatalf("local ref not resolved in additionalProperties: %#v", mounts)
	}
	labels := model.Properties["labels"]
	if labels.AdditionalProperties == nil || !*labels.AdditionalProperties {
		t.Fatalf("additionalProperties=true not parsed: %#v", labels)
	}
	if len(model.Unsupported) != 0 || len(mounts.Unsupported) != 0 {
		t.Fatalf("supported constructs reported unsupported: root=%v mounts=%v", model.Unsupported, mounts.Unsupported)
	}
}

func TestParseResolvesNestedLocalReference(t *testing.T) {
	model, err := schema.Parse([]byte(`{
		"properties":{"delivery":{"$ref":"#/definitions/config/properties/delivery"}},
		"definitions":{"config":{"properties":{"delivery":{"type":"object","properties":{"enabled":{"type":"boolean"}}}}}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := model.Properties["delivery"].Properties["enabled"]; got == nil || len(got.Types) != 1 || got.Types[0] != "boolean" {
		t.Fatalf("nested reference not resolved: %#v", got)
	}
}

func TestParseResolvesEscapedLocalReference(t *testing.T) {
	model, err := schema.Parse([]byte(`{
		"properties":{"value":{"$ref":"#/definitions/a~1b/properties/a~0b"}},
		"definitions":{"a/b":{"properties":{"a~b":{"type":"string"}}}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := model.Properties["value"]; len(got.Types) != 1 || got.Types[0] != "string" {
		t.Fatalf("escaped reference not resolved: %#v", got)
	}
}

func TestParseRejectsUnresolvedNestedLocalReference(t *testing.T) {
	_, err := schema.Parse([]byte(`{
		"properties":{"value":{"$ref":"#/definitions/config/properties/missing"}},
		"definitions":{"config":{"properties":{}}}
	}`))
	if err == nil {
		t.Fatal("Parse accepted an unresolved nested reference")
	}
}

func TestParseRejectsInvalidPointerEscape(t *testing.T) {
	_, err := schema.Parse([]byte(`{
		"properties":{"value":{"$ref":"#/definitions/config/properties/a~2b"}},
		"definitions":{"config":{"properties":{"a~2b":{"type":"string"}}}}
	}`))
	if err == nil {
		t.Fatal("Parse accepted an invalid pointer escape")
	}
}

func TestParseSupportsOneOfAndNot(t *testing.T) {
	model, err := schema.Parse([]byte(`{
		"oneOf":[{"type":"string","minLength":1},{"type":"object","additionalProperties":true}],
		"not":{"required":["user","users"]}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(model.OneOf) != 2 || model.OneOf[0].Types[0] != "string" || model.OneOf[1].Types[0] != "object" {
		t.Fatalf("oneOf branches were not parsed: %#v", model.OneOf)
	}
	if model.Not == nil || !model.Not.Required["user"] || !model.Not.Required["users"] {
		t.Fatalf("not schema was not parsed: %#v", model.Not)
	}
	if len(model.Unsupported) != 0 {
		t.Fatalf("supported constructs reported unsupported: %v", model.Unsupported)
	}
}

func TestParseRejectsInvalidOneOfAndNot(t *testing.T) {
	for _, input := range []string{`{"oneOf":[]}`, `{"oneOf":["string"]}`, `{"not":[]}`} {
		if _, err := schema.Parse([]byte(input)); err == nil {
			t.Errorf("Parse(%s) accepted invalid schema", input)
		}
	}
}

func TestParseReportsEveryUnsupportedKeyword(t *testing.T) {
	model, err := schema.Parse([]byte(`{
		"additionalProperties":false,
		"patternProperties":{"^x-":{"type":"string"}},
		"minProperties":1,
		"const":"fixed",
		"$defs":{"thing":{"type":"string"}},
		"dependentRequired":{"name":["value"]}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"$defs", "const", "dependentRequired", "minProperties", "patternProperties"}
	if len(model.Unsupported) != len(want) {
		t.Fatalf("unsupported constructs = %v, want %v", model.Unsupported, want)
	}
	for i := range want {
		if model.Unsupported[i] != want[i] {
			t.Fatalf("unsupported constructs = %v, want %v", model.Unsupported, want)
		}
	}
}
