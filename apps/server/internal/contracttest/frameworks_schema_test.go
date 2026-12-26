package contracttest

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func requiredFields(schema map[string]any) []string {
	var fields []string
	for _, field := range schema["required"].([]any) {
		fields = append(fields, field.(string))
	}
	return fields
}

func TestSchema_FrameworkObjectsAreClosed(t *testing.T) {
	c, err := Load()
	require.NoError(t, err)
	objects := 0
	for name, schema := range c.Components.Schemas {
		if !strings.HasPrefix(name, "Framework") || schema["type"] != "object" {
			continue
		}
		objects++
		require.Equal(t, false, schema["additionalProperties"], name)
	}
	require.Greater(t, objects, 10)
	for name, added := range map[string][]string{
		"FrameworkVersionStatus": {"name", "publisher", "released", "position"},
		"FrameworkReadHead":      {"framework_name", "previous", "following"},
	} {
		schema := c.Components.Schemas[name]
		for _, field := range added {
			require.Contains(t, schema["properties"], field, name)
			require.False(t, slices.Contains(requiredFields(schema), field), name+"."+field)
		}
	}
}

func TestSchema_FrameworkNavigationValues(t *testing.T) {
	c, err := Load()
	require.NoError(t, err)
	const status = `{"controls":1,"edges_resolved":0,"edges_unresolved":0,"access":"licensed","readable":false`
	const head = `{"handle":"fw:fw-alpha:1#A","citation":"A","kind":"control","access":"licensed","text_withheld":true`
	for _, tc := range []struct {
		schema, body string
		valid        bool
	}{
		{"FrameworkVersionStatus", status + `}`, true},
		{"FrameworkVersionStatus", status + `,"name":"Invented","publisher":"Invented","released":"2099-01-01","position":1}`, true},
		{"FrameworkVersionStatus", status + `,"released":"-infinity"}`, false},
		{"FrameworkVersionStatus", status + `,"released":null}`, false},
		{"FrameworkVersionStatus", status + `,"position":0}`, false},
		{"FrameworkReadHead", head + `}`, true},
		{"FrameworkReadHead", head + `,"framework_name":"Invented","previous":{"citation":"0"},"following":{"citation":"B","kind":"control","title":"Invented"}}`, true},
		{"FrameworkReadHead", head + `,"following":{"citation":"B","text_withheld":true}}`, false},
		{"FrameworkOutlineEntry", `{"citation":"A","kind":"section","depth":0}`, true},
		{"FrameworkOutlineEntry", `{"citation":"A","kind":"section"}`, false},
		{"FrameworkOutlineEntry", `{"citation":"A","depth":-1}`, false},
		{"FrameworkOutlineEntry", `{"citation":"A","depth":0,"readable":true}`, false},
		{"FrameworkOutlineResult", `{"release":"20990101","access_set_version":"x","next":"opaque"}`, false},
	} {
		value, decodeErr := decodeJSON([]byte(tc.body))
		require.NoError(t, decodeErr)
		valid := c.validate(map[string]any{"$ref": "#/components/schemas/" + tc.schema}, value) == nil
		require.Equal(t, tc.valid, valid, tc.body)
	}
}
