package mcp

import (
	"reflect"
	"strings"
)

// Protocol versions this server can negotiate, newest first. Clients that
// request an unsupported version receive ProtocolVersion.
var SupportedProtocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

// ProtocolVersion is the newest MCP specification version supported.
const ProtocolVersion = "2025-06-18"

// NegotiateProtocolVersion returns the version the server will speak for a
// client-requested version.
func NegotiateProtocolVersion(requested string) string {
	for _, v := range SupportedProtocolVersions {
		if v == requested {
			return v
		}
	}
	return ProtocolVersion
}

// ErrorCategory classifies tool execution failures. Values are a stable contract.
type ErrorCategory string

// Tool error categories.
const (
	// ErrInvalidArguments: the arguments are malformed, missing, or out of range. Fix the call.
	ErrInvalidArguments ErrorCategory = "invalid_arguments"
	// ErrNotFound: the arguments are valid but name nothing that exists (document, component, repository).
	ErrNotFound ErrorCategory = "not_found"
	// ErrUnavailable: a backing source (for example the documentation index) is missing or degraded.
	ErrUnavailable ErrorCategory = "unavailable"
	// ErrResourceLimit: the request exceeds a documented size or rate bound.
	ErrResourceLimit ErrorCategory = "resource_limit"
	// ErrInternal: an unexpected server failure. Retrying may help; report persistent failures.
	ErrInternal ErrorCategory = "internal"
)

// ToolError is the structured body of a failed tool call (isError: true).
type ToolError struct {
	Category  ErrorCategory `json:"category"`
	Message   string        `json:"message"`
	Retryable bool          `json:"retryable"`
	Hint      string        `json:"hint,omitempty"`
}

// ToolErrorResult is the structuredContent of a failed tool call.
type ToolErrorResult struct {
	Error ToolError `json:"error"`
}

func invalidArgs(msg, hint string) *ToolError {
	return &ToolError{Category: ErrInvalidArguments, Message: msg, Hint: hint}
}

func notFound(msg, hint string) *ToolError {
	return &ToolError{Category: ErrNotFound, Message: msg, Hint: hint}
}

// JSON-RPC error codes defined by the MCP specification.
const (
	// CodeResourceNotFound is returned by resources/read for an unknown URI.
	CodeResourceNotFound = -32002
)

// schemaOf derives a JSON Schema (draft 2020-12 subset) from a Go type so that
// output schemas can never drift from the DTOs actually serialized.
func schemaOf(t reflect.Type) map[string]any {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Slice, reflect.Array:
		return map[string]any{"type": "array", "items": schemaOf(t.Elem())}
	case reflect.Map:
		return map[string]any{"type": "object", "additionalProperties": schemaOf(t.Elem())}
	case reflect.Struct:
		props := map[string]any{}
		var required []string
		collectFields(t, props, &required)
		s := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			s["required"] = required
		}
		return s
	default:
		return map[string]any{}
	}
}

func collectFields(t reflect.Type, props map[string]any, required *[]string) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		if f.Anonymous && name == "" {
			ft := f.Type
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				collectFields(ft, props, required)
				continue
			}
		}
		if name == "" {
			name = f.Name
		}
		props[name] = schemaOf(f.Type)
		if !strings.Contains(opts, "omitempty") {
			*required = append(*required, name)
		}
	}
}
