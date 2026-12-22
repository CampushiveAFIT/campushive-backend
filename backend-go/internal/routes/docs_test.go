package routes

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"campus-hive/backend-go/internal/openapi"
)

func TestOpenAPIErrorResponsesMatchHTTPErrorEnvelope(t *testing.T) {
	document := openapi.New("test", "1.0", "test")
	documentAuthPaths(document)
	documentUserPaths(document)
	documentUniversityPaths(document)
	documentModerationPaths(document)
	documentMediaPaths(document)

	var spec struct {
		Paths map[string]map[string]struct {
			Security  []map[string][]any `json:"security"`
			Responses map[string]struct {
				Description string `json:"description"`
				Content     map[string]struct {
					Schema map[string]any `json:"schema"`
				} `json:"content"`
			} `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(document.JSON(), &spec); err != nil {
		t.Fatalf("decode generated OpenAPI: %v", err)
	}

	for path, methods := range spec.Paths {
		for method, operation := range methods {
			if operation.Security != nil {
				if _, ok := operation.Responses["401"]; !ok {
					t.Errorf("%s %s has bearer security but no unauthorized response", method, path)
				}
			}
			for status, response := range operation.Responses {
				if len(status) != 3 || status[0] < '4' {
					continue
				}
				t.Run(fmt.Sprintf("%s_%s_%s", method, path, status), func(t *testing.T) {
					mediaType, ok := response.Content["application/json"]
					if !ok {
						t.Fatal("error response has no application/json schema")
					}
					schema := mediaType.Schema
					properties, ok := schema["properties"].(map[string]any)
					if !ok {
						t.Fatalf("error response properties have wrong type: %#v", schema["properties"])
					}
					if _, ok := properties["data"]; ok {
						t.Fatal("error response incorrectly documents the success data field")
					}
					successProperty, ok := properties["success"].(map[string]any)
					if !ok || successProperty["type"] != "boolean" {
						t.Fatalf("error response has invalid success property: %#v", properties["success"])
					}
					successValues, ok := successProperty["enum"].([]any)
					if !ok || len(successValues) != 1 || successValues[0] != false {
						t.Errorf("error response success enum = %#v, want [false]", successProperty["enum"])
					}
					errorProperty, ok := properties["error"].(map[string]any)
					if !ok {
						t.Fatalf("error response has no error object: %#v", properties["error"])
					}
					requiredErrorFields, ok := errorProperty["required"].([]any)
					if !ok || len(requiredErrorFields) != 2 || requiredErrorFields[0] != "code" || requiredErrorFields[1] != "message" {
						t.Errorf("error object required fields = %#v, want [code message]", errorProperty["required"])
					}
					errorProperties, ok := errorProperty["properties"].(map[string]any)
					if !ok {
						t.Fatalf("error object has no properties: %#v", errorProperty["properties"])
					}
					for _, field := range []string{"code", "message", "details"} {
						if _, ok := errorProperties[field]; !ok {
							t.Errorf("error schema is missing %q", field)
						}
					}
				})
			}
		}
	}
}

func TestModerationOpenAPIIncludesUnauthorizedAndPostCommitFailure(t *testing.T) {
	document := openapi.New("test", "1.0", "test")
	documentModerationPaths(document)

	var spec struct {
		Paths map[string]map[string]struct {
			Responses map[string]struct {
				Description string `json:"description"`
			} `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(document.JSON(), &spec); err != nil {
		t.Fatalf("decode generated OpenAPI: %v", err)
	}

	for path, method := range map[string]string{
		"/reports":                       "post",
		"/moderation/reports":            "get",
		"/moderation/reports/{id}":       "patch",
		"/moderation/users/{id}/suspend": "post",
	} {
		if _, ok := spec.Paths[path][method].Responses["401"]; !ok {
			t.Errorf("%s %s is missing its unauthorized response", method, path)
		}
	}

	suspend := spec.Paths["/moderation/users/{id}/suspend"]["post"].Responses
	response, ok := suspend["500"]
	if !ok {
		t.Fatal("suspension endpoint is missing its post-commit failure response")
	}
	const expected = "suspension was already committed"
	if !strings.Contains(response.Description, expected) {
		t.Errorf("500 description %q does not explain post-commit suspension failure", response.Description)
	}
}
