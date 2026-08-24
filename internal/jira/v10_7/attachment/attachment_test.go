package attachment

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chiendao1808/atlassian-mcp/internal/jira/client"
	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7/common"
	"github.com/chiendao1808/atlassian-mcp/internal/result"
)

const t06BearerToken = "t06-fixture-token"

type Service struct{ *common.Service }

func newT06Service(t *testing.T, handler http.Handler, attachmentMaxBytes ...int64) *Service {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	httpClient := client.New(server.URL, server.Client(), 1<<20).WithAuthenticator(client.NewBearerAuthenticator(t06BearerToken))
	return &Service{common.NewService(httpClient, attachmentMaxBytes...)}
}

func (s *Service) GetAttachmentCapabilities(ctx context.Context, input struct{}) result.Envelope {
	return GetAttachmentCapabilities(ctx, s.Service, input)
}

func (s *Service) AddIssueAttachment(ctx context.Context, input AddIssueAttachmentInput) result.Envelope {
	return AddIssueAttachment(ctx, s.Service, input)
}

func (s *Service) GetAttachment(ctx context.Context, input GetAttachmentInput) result.Envelope {
	return GetAttachment(ctx, s.Service, input)
}

func (s *Service) DeleteIssueAttachment(ctx context.Context, input DeleteIssueAttachmentInput) result.Envelope {
	return DeleteIssueAttachment(ctx, s.Service, input)
}

func TestAttachmentCapabilitiesPassThroughMetadataAndRedactSensitiveValues(t *testing.T) {
	const responseSecret = "t08-attachment-response-secret"
	var seenMethod, seenPath, seenQuery, seenAuth string

	svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMethod = r.Method
		seenPath = r.URL.Path
		seenQuery = r.URL.RawQuery
		seenAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"enabled":true,"uploadLimit":10485760,"token":"`+responseSecret+`"}`)
	}))

	out := svc.GetAttachmentCapabilities(context.Background(), struct{}{})
	if !out.Success || out.Tool != "jira_get_attachment_capabilities" {
		t.Fatalf("out=%+v", out)
	}
	if seenMethod != http.MethodGet || seenPath != "/rest/api/2/attachment/meta" || seenQuery != "" {
		t.Fatalf("method=%q path=%q query=%q", seenMethod, seenPath, seenQuery)
	}
	if seenAuth != "Bearer "+t06BearerToken {
		t.Fatalf("Authorization=%q, want Bearer fixture", seenAuth)
	}

	data, ok := out.Data.(map[string]any)
	if !ok {
		t.Fatalf("data=%T %#v, want native metadata object", out.Data, out.Data)
	}
	if data["enabled"] != true || data["uploadLimit"] != float64(10485760) {
		t.Fatalf("metadata=%#v, want enabled=true and uploadLimit=10485760", data)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	if strings.Contains(string(raw), responseSecret) || !strings.Contains(string(raw), "[REDACTED]") {
		t.Fatalf("metadata result redaction=%s", raw)
	}
}

func TestAddIssueAttachmentUsesV10MultipartContract(t *testing.T) {
	const responseSecret = "t08-upload-response-secret"
	content := []byte("report\x00bytes\n")
	var seenMethod, seenPath, seenAuth, seenToken, seenContentType string
	var seenFilename string
	var seenContent []byte

	svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMethod = r.Method
		seenPath = r.URL.Path
		seenAuth = r.Header.Get("Authorization")
		seenToken = r.Header.Get("X-Atlassian-Token")
		seenContentType = r.Header.Get("Content-Type")
		if !strings.HasPrefix(seenContentType, "multipart/form-data; boundary=") {
			t.Errorf("Content-Type=%q, want generated multipart/form-data boundary", seenContentType)
		}
		if strings.Contains(seenContentType, "application/json") {
			t.Errorf("upload used JSON content type: %q", seenContentType)
		}

		reader, err := r.MultipartReader()
		if err != nil {
			t.Errorf("multipart reader: %v", err)
			return
		}
		part, err := reader.NextPart()
		if err != nil {
			t.Errorf("first multipart part: %v", err)
			return
		}
		if part.FormName() != "file" {
			t.Errorf("multipart field=%q, want file", part.FormName())
		}
		seenFilename = part.FileName()
		seenContent, err = io.ReadAll(part)
		if err != nil {
			t.Errorf("read multipart content: %v", err)
			return
		}
		if _, err := reader.NextPart(); err != io.EOF {
			t.Errorf("multipart parts continued with err=%v, want io.EOF", err)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `[{"id":"10020","filename":"report.pdf","token":"`+responseSecret+`"}]`)
	}))

	out := svc.AddIssueAttachment(context.Background(), AddIssueAttachmentInput{
		IssueIDOrKey:  "PROJ-123",
		Filename:      "report.pdf",
		ContentBase64: base64.StdEncoding.EncodeToString(content),
	})
	if !out.Success || out.Tool != "jira_add_issue_attachment" {
		t.Fatalf("out=%+v", out)
	}
	if seenMethod != http.MethodPost || seenPath != "/rest/api/2/issue/PROJ-123/attachments" {
		t.Fatalf("method=%q path=%q", seenMethod, seenPath)
	}
	if seenAuth != "Bearer "+t06BearerToken {
		t.Fatalf("Authorization=%q, want Bearer fixture", seenAuth)
	}
	if seenToken != "no-check" {
		t.Fatalf("X-Atlassian-Token=%q, want exact v10.7 value no-check", seenToken)
	}
	if seenFilename != "report.pdf" || string(seenContent) != string(content) {
		t.Fatalf("multipart filename=%q content=%q, want filename=%q content=%q", seenFilename, seenContent, "report.pdf", content)
	}
	attachments, ok := out.Data.([]any)
	if !ok || len(attachments) != 1 {
		t.Fatalf("data=%T %#v, want one native attachment response item", out.Data, out.Data)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal upload result: %v", err)
	}
	if strings.Contains(string(raw), responseSecret) || !strings.Contains(string(raw), "[REDACTED]") {
		t.Fatalf("upload result redaction=%s", raw)
	}
}

func TestGetAttachmentUsesExactPathBearerAndRedaction(t *testing.T) {
	const responseSecret = "t08-get-response-secret"
	var seenMethod, seenPath, seenQuery, seenAuth string

	svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMethod = r.Method
		seenPath = r.URL.Path
		seenQuery = r.URL.RawQuery
		seenAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"10020","filename":"report.pdf","token":"`+responseSecret+`"}`)
	}))

	out := svc.GetAttachment(context.Background(), GetAttachmentInput{AttachmentID: "10020"})
	if !out.Success || out.Tool != "jira_get_attachment" {
		t.Fatalf("out=%+v", out)
	}
	if seenMethod != http.MethodGet || seenPath != "/rest/api/2/attachment/10020" || seenQuery != "" {
		t.Fatalf("method=%q path=%q query=%q", seenMethod, seenPath, seenQuery)
	}
	if seenAuth != "Bearer "+t06BearerToken {
		t.Fatalf("Authorization=%q, want Bearer fixture", seenAuth)
	}
	data, ok := out.Data.(map[string]any)
	if !ok || data["id"] != "10020" || data["filename"] != "report.pdf" {
		t.Fatalf("data=%T %#v, want native attachment metadata", out.Data, out.Data)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal attachment result: %v", err)
	}
	if strings.Contains(string(raw), responseSecret) || !strings.Contains(string(raw), "[REDACTED]") {
		t.Fatalf("attachment result redaction=%s", raw)
	}
}

func TestDeleteIssueAttachmentUsesExactPathBearerAndNoContent(t *testing.T) {
	var seenMethod, seenPath, seenQuery, seenAuth string
	var seenBody []byte

	svc := newT06Service(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMethod = r.Method
		seenPath = r.URL.Path
		seenQuery = r.URL.RawQuery
		seenAuth = r.Header.Get("Authorization")
		seenBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusNoContent)
	}))

	out := svc.DeleteIssueAttachment(context.Background(), DeleteIssueAttachmentInput{AttachmentID: "10020"})
	if !out.Success || out.Tool != "jira_delete_issue_attachment" {
		t.Fatalf("out=%+v", out)
	}
	if seenMethod != http.MethodDelete || seenPath != "/rest/api/2/attachment/10020" || seenQuery != "" {
		t.Fatalf("method=%q path=%q query=%q", seenMethod, seenPath, seenQuery)
	}
	if seenAuth != "Bearer "+t06BearerToken {
		t.Fatalf("Authorization=%q, want Bearer fixture", seenAuth)
	}
	if len(seenBody) != 0 {
		t.Fatalf("delete request body=%q, want empty", seenBody)
	}
}

func TestAttachmentPathValidationRejectsUnsafeSegmentsBeforeNetwork(t *testing.T) {
	cases := []struct {
		name     string
		segments []string
		call     func(*Service, string) result.Envelope
	}{
		{
			name:     "upload issue key",
			segments: []string{"PROJ/123", ".", ".."},
			call: func(s *Service, segment string) result.Envelope {
				return s.AddIssueAttachment(context.Background(), AddIssueAttachmentInput{
					IssueIDOrKey:  segment,
					Filename:      "report.pdf",
					ContentBase64: base64.StdEncoding.EncodeToString([]byte("ok")),
				})
			},
		},
		{
			name:     "get attachment id",
			segments: []string{"100/20", ".", ".."},
			call: func(s *Service, segment string) result.Envelope {
				return s.GetAttachment(context.Background(), GetAttachmentInput{AttachmentID: segment})
			},
		},
		{
			name:     "delete attachment id",
			segments: []string{"100/20", ".", ".."},
			call: func(s *Service, segment string) result.Envelope {
				return s.DeleteIssueAttachment(context.Background(), DeleteIssueAttachmentInput{AttachmentID: segment})
			},
		},
	}

	for _, tc := range cases {
		for _, segment := range tc.segments {
			segment := segment
			t.Run(tc.name+"/"+segment, func(t *testing.T) {
				calls := 0
				svc := newT06Service(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
				out := tc.call(svc, segment)
				if out.Success || out.Error == nil || out.Error.Code != "VALIDATION_ERROR" {
					t.Fatalf("out=%+v", out)
				}
				if calls != 0 {
					t.Fatalf("invalid path sent %d requests", calls)
				}
			})
		}
	}
}

func TestAddIssueAttachmentRejectsControlCharacterFilenamesBeforeNetwork(t *testing.T) {
	for _, tc := range []struct {
		name     string
		filename string
	}{
		{name: "carriage return", filename: "report\r.pdf"},
		{name: "line feed", filename: "report\n.pdf"},
		{name: "NUL", filename: "report\x00.pdf"},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			svc := newT06Service(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
			out := svc.AddIssueAttachment(context.Background(), AddIssueAttachmentInput{
				IssueIDOrKey:  "PROJ-1",
				Filename:      tc.filename,
				ContentBase64: base64.StdEncoding.EncodeToString([]byte("ok")),
			})
			if out.Success || out.Error == nil || out.Error.Code != "VALIDATION_ERROR" {
				t.Fatalf("out=%+v", out)
			}
			if calls != 0 {
				t.Fatalf("unsafe filename sent %d requests", calls)
			}
		})
	}
}

func TestAddIssueAttachmentRejectsCRLFInflatedBase64BeforeNetwork(t *testing.T) {
	calls := 0
	svc := newT06Service(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }), 4)

	out := svc.AddIssueAttachment(context.Background(), AddIssueAttachmentInput{
		IssueIDOrKey:  "PROJ-1",
		Filename:      "report.txt",
		ContentBase64: base64.StdEncoding.EncodeToString([]byte("ok")) + "\r\n\r\n",
	})
	if out.Success || out.Error == nil || out.Error.Code != "VALIDATION_ERROR" || calls != 0 {
		t.Fatalf("out=%+v requests=%d, want validation failure before network", out, calls)
	}
}
