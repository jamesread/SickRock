package codemode

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jamesread/SickRock/internal/iam"
)

// MethodSpec describes one API method to scripts and to the assistants that write them.
type MethodSpec struct {
	Request     any    `json:"request"`
	Response    any    `json:"response"`
	Description string `json:"description,omitempty"`
	Permission  string `json:"permission,omitempty"`
	Write       bool   `json:"write"`
}

type openAPIDoc struct {
	Paths map[string]struct {
		Post struct {
			RequestBody struct {
				Content jsonContent `json:"content"`
			} `json:"requestBody"`
			Responses map[string]struct {
				Content jsonContent `json:"content"`
			} `json:"responses"`
			Description string `json:"description"`
		} `json:"post"`
	} `json:"paths"`
	Components struct {
		Schemas map[string]any `json:"schemas"`
	} `json:"components"`
}

type jsonContent struct {
	JSON struct {
		Schema any `json:"schema"`
	} `json:"application/json"`
}

// BuildSpec describes the methods scripts may call, from the API's OpenAPI document, with every
// schema reference replaced by the schema itself.
func BuildSpec(openAPI []byte) (map[string]MethodSpec, error) {
	var doc openAPIDoc
	if err := json.Unmarshal(openAPI, &doc); err != nil {
		return nil, fmt.Errorf("parse OpenAPI document: %w", err)
	}
	out := make(map[string]MethodSpec, len(allowedMethods))
	for method := range allowedMethods {
		path, ok := doc.Paths["/api"+procedure(method)]
		if !ok {
			return nil, fmt.Errorf("the OpenAPI document does not describe %s", method)
		}
		out[method] = MethodSpec{
			Description: path.Post.Description,
			Permission:  iam.RequiredPermission(procedure(method)),
			Request:     inlineSchema(path.Post.RequestBody.Content.JSON.Schema, doc.Components.Schemas, nil),
			Response:    inlineSchema(path.Post.Responses["200"].Content.JSON.Schema, doc.Components.Schemas, nil),
			Write:       isWrite(method),
		}
	}
	return out, nil
}

// inlineSchema copies a schema with its references resolved. open holds the references being
// resolved, so a schema that contains itself ends with its name rather than recursing forever.
func inlineSchema(node any, schemas map[string]any, open []string) any {
	switch v := node.(type) {
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = inlineSchema(v[i], schemas, open)
		}
		return out
	case map[string]any:
		if ref, ok := v["$ref"].(string); ok {
			return resolveRef(ref, schemas, open)
		}
		return inlineObject(v, schemas, open)
	}
	return node
}

func resolveRef(ref string, schemas map[string]any, open []string) any {
	name := strings.TrimPrefix(ref, "#/components/schemas/")
	if slices.Contains(open, name) {
		return map[string]any{"type": "object", "description": "recursive: " + name}
	}
	return inlineSchema(schemas[name], schemas, append(slices.Clip(open), name))
}

func inlineObject(v map[string]any, schemas map[string]any, open []string) any {
	out := make(map[string]any, len(v))
	for k, child := range v {
		// Titles repeat the proto name of each field, and only add length here.
		if _, isText := child.(string); k == "title" && isText {
			continue
		}
		out[k] = inlineSchema(child, schemas, open)
	}
	return out
}
