package metadata

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/chiendao1808/atlassian-mcp/internal/jira/client"
	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/common"
	"github.com/chiendao1808/atlassian-mcp/internal/result"
)

const t06BearerToken = "t06-fixture-token"

type Service struct{ *common.Service }

func newT06Service(t *testing.T, handler http.Handler) *Service {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	httpClient := client.New(server.URL, server.Client(), 1<<20).WithAuthenticator(client.NewBearerAuthenticator(t06BearerToken))
	return &Service{common.NewService(httpClient)}
}

func decodeT06Body(t *testing.T, r *http.Request) any {
	t.Helper()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatalf("read request body: %v", err)
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return nil
	}
	var body any
	if err := json.Unmarshal(b, &body); err != nil {
		t.Fatalf("decode request body %q: %v", string(b), err)
	}
	return body
}

func (s *Service) GetFields(ctx context.Context, input struct{}) result.Envelope {
	return GetFields(ctx, s.Service, input)
}

func (s *Service) CreateCustomField(ctx context.Context, input CreateCustomFieldInput) result.Envelope {
	return CreateCustomField(ctx, s.Service, input)
}

func (s *Service) GetIssueTypes(ctx context.Context, input struct{}) result.Envelope {
	return GetIssueTypes(ctx, s.Service, input)
}

func (s *Service) GetPriorities(ctx context.Context, input struct{}) result.Envelope {
	return GetPriorities(ctx, s.Service, input)
}

func (s *Service) GetStatuses(ctx context.Context, input struct{}) result.Envelope {
	return GetStatuses(ctx, s.Service, input)
}

func (s *Service) GetResolutions(ctx context.Context, input struct{}) result.Envelope {
	return GetResolutions(ctx, s.Service, input)
}

func TestFieldMetadataReadsUseExactEndpointsBearerAndNativeRedaction(t *testing.T) {
	const responseSecret = "t11-metadata-response-secret"
	tests := []struct {
		name     string
		tool     string
		path     string
		response string
		want     map[string]any
		call     func(*Service) result.Envelope
	}{
		{
			name:     "fields",
			tool:     "jira_get_fields",
			path:     "/rest/api/2/field",
			response: `[{"id":"customfield_91001","name":"Customer ID","custom":true,"schema":{"type":"string","customId":91001},"token":"` + responseSecret + `"}]`,
			want: map[string]any{
				"id":     "customfield_91001",
				"name":   "Customer ID",
				"custom": true,
			},
			call: func(s *Service) result.Envelope {
				return s.GetFields(context.Background(), struct{}{})
			},
		},
		{
			name:     "issue types",
			tool:     "jira_get_issue_types",
			path:     "/rest/api/2/issuetype",
			response: `[{"id":"91002","name":"Task","subtask":false,"token":"` + responseSecret + `"}]`,
			want: map[string]any{
				"id":      "91002",
				"name":    "Task",
				"subtask": false,
			},
			call: func(s *Service) result.Envelope {
				return s.GetIssueTypes(context.Background(), struct{}{})
			},
		},
		{
			name:     "priorities",
			tool:     "jira_get_priorities",
			path:     "/rest/api/2/priority",
			response: `[{"id":"91003","name":"High","statusColor":"#f15C75","token":"` + responseSecret + `"}]`,
			want: map[string]any{
				"id":          "91003",
				"name":        "High",
				"statusColor": "#f15C75",
			},
			call: func(s *Service) result.Envelope {
				return s.GetPriorities(context.Background(), struct{}{})
			},
		},
		{
			name:     "statuses",
			tool:     "jira_get_statuses",
			path:     "/rest/api/2/status",
			response: `[{"id":"91004","name":"In Progress","statusCategory":{"id":4,"key":"indeterminate"},"token":"` + responseSecret + `"}]`,
			want: map[string]any{
				"id":   "91004",
				"name": "In Progress",
			},
			call: func(s *Service) result.Envelope {
				return s.GetStatuses(context.Background(), struct{}{})
			},
		},
		{
			name:     "resolutions",
			tool:     "jira_get_resolutions",
			path:     "/rest/api/2/resolution",
			response: `[{"id":"91005","name":"Fixed","token":"` + responseSecret + `"}]`,
			want: map[string]any{
				"id":   "91005",
				"name": "Fixed",
			},
			call: func(s *Service) result.Envelope {
				return s.GetResolutions(context.Background(), struct{}{})
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var seenMethod, seenPath, seenQuery, seenAuth string
			svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seenMethod = r.Method
				seenPath = r.URL.Path
				seenQuery = r.URL.RawQuery
				seenAuth = r.Header.Get("Authorization")
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.response)
			}))

			out := tc.call(svc)
			if !out.Success || out.Tool != tc.tool {
				t.Fatalf("out=%+v, want successful %s", out, tc.tool)
			}
			if seenMethod != http.MethodGet || seenPath != tc.path || seenQuery != "" {
				t.Fatalf("method=%q path=%q query=%q, want GET %s with no query", seenMethod, seenPath, seenQuery, tc.path)
			}
			if seenAuth != "Bearer "+t06BearerToken {
				t.Fatalf("Authorization=%q, want Bearer fixture", seenAuth)
			}

			items, ok := out.Data.([]any)
			if !ok || len(items) != 1 {
				t.Fatalf("data=%T %#v, want one native metadata item", out.Data, out.Data)
			}
			item, ok := items[0].(map[string]any)
			if !ok {
				t.Fatalf("metadata item=%T %#v, want native object", items[0], items[0])
			}
			for key, want := range tc.want {
				if !reflect.DeepEqual(item[key], want) {
					t.Fatalf("metadata[%q]=%#v, want %#v", key, item[key], want)
				}
			}
			if tc.name == "fields" {
				schema, ok := item["schema"].(map[string]any)
				if !ok || schema["type"] != "string" || schema["customId"] != float64(91001) {
					t.Fatalf("field schema=%#v, want native schema data", item["schema"])
				}
			}
			raw, err := json.Marshal(out)
			if err != nil {
				t.Fatalf("marshal result: %v", err)
			}
			if strings.Contains(string(raw), responseSecret) || !strings.Contains(string(raw), "[REDACTED]") {
				t.Fatalf("metadata result redaction=%s", raw)
			}
		})
	}
}

func TestCreateCustomFieldUsesCallerFieldsOnlyAndRetainsNativeResponse(t *testing.T) {
	const responseSecret = "t11-custom-field-response-secret"
	input := CreateCustomFieldInput{
		Name:        "Customer ID",
		Description: "External customer identifier",
		Type:        "com.atlassian.jira.plugin.system.customfieldtypes:textfield",
		SearcherKey: "com.atlassian.jira.plugin.system.customfieldtypes:textsearcher",
		ProjectIDs:  []int{91010, 91011},
		IssueTypeIDs: []string{
			"91020",
			"91021",
		},
	}
	wantBody := map[string]any{
		"name":        input.Name,
		"description": input.Description,
		"type":        input.Type,
		"searcherKey": input.SearcherKey,
		"projectIds":  []any{float64(91010), float64(91011)},
		"issueTypeIds": []any{
			"91020",
			"91021",
		},
	}
	var seenMethod, seenPath, seenQuery, seenAuth string
	var seenBody any
	svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMethod = r.Method
		seenPath = r.URL.Path
		seenQuery = r.URL.RawQuery
		seenAuth = r.Header.Get("Authorization")
		seenBody = decodeT06Body(t, r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"customfield_91999","self":"https://jira.example.test/rest/api/2/field/customfield_91999","name":"Customer ID","custom":true,"schema":{"type":"string","customId":91999},"token":"`+responseSecret+`"}`)
	}))

	out := svc.CreateCustomField(context.Background(), input)
	if !out.Success || out.Tool != "jira_create_custom_field" {
		t.Fatalf("out=%+v, want successful jira_create_custom_field", out)
	}
	if seenMethod != http.MethodPost || seenPath != "/rest/api/2/field" || seenQuery != "" {
		t.Fatalf("method=%q path=%q query=%q, want POST /rest/api/2/field with no query", seenMethod, seenPath, seenQuery)
	}
	if seenAuth != "Bearer "+t06BearerToken {
		t.Fatalf("Authorization=%q, want Bearer fixture", seenAuth)
	}
	if !reflect.DeepEqual(seenBody, wantBody) {
		t.Fatalf("body=%#v, want exactly caller fields %#v", seenBody, wantBody)
	}
	if body, ok := seenBody.(map[string]any); !ok || body["id"] != nil || body["self"] != nil {
		t.Fatalf("body=%#v, must omit server-generated id/self", seenBody)
	}

	data, ok := out.Data.(map[string]any)
	if !ok || data["id"] != "customfield_91999" || data["self"] == nil {
		t.Fatalf("data=%T %#v, want native created-field id/self", out.Data, out.Data)
	}
	schema, ok := data["schema"].(map[string]any)
	if !ok || schema["customId"] != float64(91999) {
		t.Fatalf("created field schema=%#v, want native schema data", data["schema"])
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	if strings.Contains(string(raw), responseSecret) || !strings.Contains(string(raw), "[REDACTED]") {
		t.Fatalf("created field result redaction=%s", raw)
	}
}

func TestCreateCustomFieldOmitsUnsetOptionalFields(t *testing.T) {
	var seenBody any
	svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenBody = decodeT06Body(t, r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"customfield_92999","name":"Minimal","custom":true}`)
	}))

	out := svc.CreateCustomField(context.Background(), CreateCustomFieldInput{
		Name: "Minimal",
		Type: "com.atlassian.jira.plugin.system.customfieldtypes:textfield",
	})
	if !out.Success {
		t.Fatalf("out=%+v, want success", out)
	}
	want := map[string]any{
		"name": "Minimal",
		"type": "com.atlassian.jira.plugin.system.customfieldtypes:textfield",
	}
	if !reflect.DeepEqual(seenBody, want) {
		t.Fatalf("body=%#v, want only required caller fields %#v", seenBody, want)
	}
}

func TestCreateCustomFieldValidatesRequiredNameAndTypeBeforeNetwork(t *testing.T) {
	tests := []struct {
		name  string
		input CreateCustomFieldInput
	}{
		{
			name:  "missing name",
			input: CreateCustomFieldInput{Type: "com.atlassian.jira.plugin.system.customfieldtypes:textfield"},
		},
		{
			name:  "blank name",
			input: CreateCustomFieldInput{Name: "  ", Type: "com.atlassian.jira.plugin.system.customfieldtypes:textfield"},
		},
		{
			name:  "missing type",
			input: CreateCustomFieldInput{Name: "Customer ID"},
		},
		{
			name:  "blank type",
			input: CreateCustomFieldInput{Name: "Customer ID", Type: "  "},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			svc := newT06Service(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
			out := svc.CreateCustomField(context.Background(), tc.input)
			if out.Success || out.Error == nil || out.Error.Code != "VALIDATION_ERROR" {
				t.Fatalf("out=%+v, want validation failure", out)
			}
			if calls != 0 {
				t.Fatalf("invalid custom-field input sent %d requests", calls)
			}
		})
	}
}

func TestFieldMetadataErrorsAreSanitized(t *testing.T) {
	const secret = t06BearerToken
	svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"errorMessages":["denied `+secret+`"],"errors":{"field":"`+secret+`"}}`)
	}))

	out := svc.GetFields(context.Background(), struct{}{})
	if out.Success || out.Error == nil || out.Error.Code != "UPSTREAM_PERMISSION_DENIED" || out.Error.HTTPCode != http.StatusForbidden {
		t.Fatalf("out=%+v, want sanitized permission failure", out)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal error envelope: %v", err)
	}
	if strings.Contains(string(raw), secret) {
		t.Fatalf("error envelope leaked bearer token: %s", raw)
	}
}
