package common

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/chiendao1808/atlassian-mcp/internal/jira/client"
	"github.com/chiendao1808/atlassian-mcp/internal/result"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ValidationError returns the shared Jira validation failure envelope.
func ValidationError(tool, msg string) result.Envelope {
	return result.Fail("jira", tool, "VALIDATION_ERROR", msg)
}

// CleanPathSegment validates value as one non-relative URL path segment before client URL construction.
func CleanPathSegment(tool, field, value string) (string, *result.Envelope) {
	id := strings.TrimSpace(value)
	if id == "" {
		env := ValidationError(tool, field+" is required")
		return "", &env
	}
	if id == "." || id == ".." || strings.ContainsAny(id, "/?#\\") {
		env := ValidationError(tool, field+" must be one URL path segment")
		return "", &env
	}
	return id, nil
}

// Query builds Jira query parameters while omitting unset optional values.
type Query map[string][]string

// Add appends a nonblank query value.
func (q Query) Add(key, value string) Query {
	value = strings.TrimSpace(value)
	if value == "" {
		return q
	}
	if q == nil {
		q = Query{}
	}
	q[key] = append(q[key], value)
	return q
}

// CSV adds a comma-separated query value from a non-empty slice.
func (q Query) CSV(key string, values []string) Query {
	if len(values) == 0 {
		return q
	}
	return q.Add(key, strings.Join(values, ","))
}

// Int adds an optional integer query value.
func (q Query) Int(key string, value *int) Query {
	if value == nil {
		return q
	}
	return q.Add(key, strconv.Itoa(*value))
}

// Bool preserves the distinction between an omitted flag and an explicit false value.
func (q Query) Bool(key string, value *bool) Query {
	if value == nil {
		return q
	}
	return q.Add(key, strconv.FormatBool(*value))
}

// ExtractPageItems returns the first array-backed Jira page collection without inferring or fetching more pages.
func ExtractPageItems(page map[string]any, startAt int) ([]any, int) {
	for _, field := range []string{"values", "issues", "comments", "worklogs"} {
		items, ok := page[field].([]any)
		if !ok {
			continue
		}
		return items, startAt + len(items)
	}
	return nil, startAt
}

// ClientError maps sanitized Jira client failures into the shared result envelope.
func ClientError(tool, fallback string, err error) result.Envelope {
	var httpErr *client.HTTPError
	if errors.As(err, &httpErr) {
		code := httpErr.Code
		if fallback != "" {
			code = fallback
		}
		return result.FailHTTPDetail("jira", tool, code, httpErr.Message, httpErr.StatusCode, httpErr.Detail)
	}
	code := "UPSTREAM_UNREACHABLE"
	if fallback != "" {
		code = fallback
	}
	return result.Fail("jira", tool, code, "Jira request failed")
}

// MutationOK returns the common Jira 204-style mutation acknowledgement.
func MutationOK(tool string) result.Envelope {
	return result.OK("jira", tool, map[string]any{"mutationApplied": true})
}

// ToolDef finds one definition by name without relying on fixed roster positions.
func ToolDef(defs []*mcp.Tool, name string) *mcp.Tool {
	for _, def := range defs {
		if def != nil && def.Name == name {
			return def
		}
	}
	return nil
}

// AddTool binds a typed domain handler when the central roster includes its definition.
func AddTool[I any](
	server *mcp.Server,
	defs []*mcp.Tool,
	name string,
	handler func(context.Context, I) result.Envelope,
) {
	if def := ToolDef(defs, name); def != nil {
		mcp.AddTool(
			server,
			def,
			func(ctx context.Context, _ *mcp.CallToolRequest, input I) (*mcp.CallToolResult, result.Envelope, error) {
				return nil, handler(ctx, input), nil
			},
		)
	}
}
