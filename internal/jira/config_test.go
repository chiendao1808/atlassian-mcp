package jira

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chiendao1808/atlassian-mcp/internal/config"
	"github.com/chiendao1808/atlassian-mcp/internal/jira/v10_7"
)

func TestLoadConfigTreatsAbsentBaseURLAsNotRequested(t *testing.T) {
	accessTokenRead := false
	patRead := false
	cfg, requested, err := LoadConfig(func(key string) string {
		switch key {
		case "JIRA_API_VERSION":
			return "10.7"
		case "JIRA_ACCESS_TOKEN":
			accessTokenRead = true
			return "fixture-access-token-must-not-be-read"
		case "JIRA_PAT":
			patRead = true
			return "fixture-pat-must-not-be-read"
		default:
			return ""
		}
	}, config.Shared{})
	if err != nil || requested || cfg.BaseURL != nil {
		t.Fatal("absent JIRA_BASE_URL should leave Jira unrequested without an error")
	}
	if accessTokenRead || patRead {
		t.Fatal("Jira credentials should not be read when JIRA_BASE_URL is absent")
	}
}

func TestLoadConfigVersionAndAccessToken(t *testing.T) {
	const (
		fixtureAccessToken = "fixture-access-token-must-not-leak"
		fixturePAT         = "fixture-pat-must-not-be-accepted"
	)

	tests := []struct {
		name            string
		version         string
		accessToken     string
		pat             string
		wantVersion     APIVersion
		wantAccessToken string
		wantTokenRead   bool
		wantErrorPart   []string
	}{
		{
			name:        "unset version selects legacy without access token",
			accessToken: fixtureAccessToken,
			pat:         fixturePAT,
			wantVersion: APIVersionLegacy,
		},
		{
			name:        "legacy version does not require or retain access token",
			version:     " legacy ",
			accessToken: fixtureAccessToken,
			pat:         fixturePAT,
			wantVersion: APIVersionLegacy,
		},
		{
			name:            "10.7 retains nonblank access token privately",
			version:         " 10.7 ",
			accessToken:     fixtureAccessToken,
			pat:             fixturePAT,
			wantVersion:     APIVersion10_7,
			wantAccessToken: fixtureAccessToken,
			wantTokenRead:   true,
		},
		{
			name:          "10.7 rejects missing access token",
			version:       "10.7",
			pat:           fixturePAT,
			wantTokenRead: true,
			wantErrorPart: []string{"JIRA_ACCESS_TOKEN"},
		},
		{
			name:          "10.7 rejects blank access token",
			version:       "10.7",
			accessToken:   " \t\n",
			pat:           fixturePAT,
			wantTokenRead: true,
			wantErrorPart: []string{"JIRA_ACCESS_TOKEN"},
		},
		{
			name:          "unsupported version names setting and supported values",
			version:       "10.8",
			accessToken:   fixtureAccessToken,
			pat:           fixturePAT,
			wantErrorPart: []string{"JIRA_API_VERSION", "legacy", "10.7"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			accessTokenRead := false
			patRead := false
			cfg, requested, err := LoadConfig(func(key string) string {
				switch key {
				case "JIRA_BASE_URL":
					return "https://jira.internal.example.com/jira"
				case "JIRA_API_VERSION":
					return tt.version
				case "JIRA_ACCESS_TOKEN":
					accessTokenRead = true
					return tt.accessToken
				case "JIRA_PAT":
					patRead = true
					return tt.pat
				default:
					return ""
				}
			}, config.Shared{})

			if len(tt.wantErrorPart) > 0 {
				if err == nil {
					t.Fatal("expected static configuration error")
				}
				if strings.Contains(err.Error(), fixturePAT) || strings.Contains(err.Error(), fixtureAccessToken) {
					t.Fatal("static configuration error echoed a fixture credential")
				}
				for _, part := range tt.wantErrorPart {
					if !strings.Contains(err.Error(), part) {
						t.Fatalf("static configuration error omitted %q", part)
					}
				}
				if patRead {
					t.Fatal("JIRA_PAT was read or accepted")
				}
				if accessTokenRead != tt.wantTokenRead {
					t.Fatalf("JIRA_ACCESS_TOKEN read=%v, want %v", accessTokenRead, tt.wantTokenRead)
				}
				return
			}

			if err != nil {
				t.Fatal("unexpected static configuration error")
			}
			if !requested {
				t.Fatal("requested=false for configured Jira")
			}
			if cfg.APIVersion != tt.wantVersion {
				t.Fatalf("API version = %q, want %q", cfg.APIVersion, tt.wantVersion)
			}
			if patRead {
				t.Fatal("JIRA_PAT was read or accepted")
			}
			if accessTokenRead != tt.wantTokenRead {
				t.Fatalf("JIRA_ACCESS_TOKEN read=%v, want %v", accessTokenRead, tt.wantTokenRead)
			}
			if tt.wantAccessToken != "" {
				if !privateConfigStringEquals(cfg, tt.wantAccessToken) {
					t.Fatal("configured access token was not retained privately")
				}
			} else if privateConfigStringEquals(cfg, fixtureAccessToken) {
				t.Fatal("legacy configuration retained access token")
			}
		})
	}
}

func privateConfigStringEquals(cfg Config, want string) bool {
	value := reflect.ValueOf(cfg)
	typeOfValue := value.Type()
	for index := 0; index < value.NumField(); index++ {
		field := typeOfValue.Field(index)
		if field.PkgPath == "" || value.Field(index).Kind() != reflect.String {
			continue
		}
		if value.Field(index).String() == want {
			return true
		}
	}
	return false
}

func TestLoadConfigNormalizesAndRejectsBadURLs(t *testing.T) {
	cfg, requested, err := LoadConfig(func(key string) string {
		if key == "JIRA_BASE_URL" {
			return "  https://jira.internal.example.com/jira/  "
		}
		return ""
	}, config.Shared{})
	if err != nil || !requested {
		t.Fatalf("requested=%v err=%v", requested, err)
	}
	if cfg.BaseURL.String() != "https://jira.internal.example.com/jira" {
		t.Fatalf("base URL = %s", cfg.BaseURL)
	}

	_, _, err = LoadConfig(func(key string) string {
		if key == "JIRA_BASE_URL" {
			return "https://jira.internal.example.com/jira?x=1"
		}
		return ""
	}, config.Shared{})
	if err == nil {
		t.Fatal("query component should be rejected")
	}
}

func TestLoadConfigValidatesCAOnlyWhenVerifyTrue(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.pem")
	_, _, err := LoadConfig(func(key string) string {
		switch key {
		case "JIRA_BASE_URL":
			return "https://jira.internal.example.com/jira"
		case "JIRA_CA_FILE":
			return missing
		default:
			return ""
		}
	}, config.Shared{TLSVerify: false})
	if err != nil {
		t.Fatalf("CA should be ignored when verify=false: %v", err)
	}

	_, _, err = LoadConfig(func(key string) string {
		switch key {
		case "JIRA_BASE_URL":
			return "https://jira.internal.example.com/jira"
		case "JIRA_CA_FILE":
			return missing
		default:
			return ""
		}
	}, config.Shared{TLSVerify: true})
	if err == nil {
		t.Fatal("missing CA should fail when verify=true")
	}

	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, []byte("not checked here"), 0600); err != nil {
		t.Fatal(err)
	}
	_, _, err = LoadConfig(func(key string) string {
		switch key {
		case "JIRA_BASE_URL":
			return "https://jira.internal.example.com/jira"
		case "JIRA_CA_FILE":
			return ca
		default:
			return ""
		}
	}, config.Shared{TLSVerify: true})
	if err != nil {
		t.Fatalf("existing CA should pass static config: %v", err)
	}
}

func TestLoadConfigAttachmentMaxBytes(t *testing.T) {
	const defaultMaxBytes int64 = 104857600

	tests := []struct {
		name     string
		maxBytes string
		want     int64
		wantErr  bool
	}{
		{
			name: "unset uses the documented 100 MiB default",
			want: defaultMaxBytes,
		},
		{
			name:     "positive decimal override",
			maxBytes: "7",
			want:     7,
		},
		{
			name:     "whitespace override uses the documented 100 MiB default",
			maxBytes: " \t ",
			want:     defaultMaxBytes,
		},
		{
			name:     "zero override is rejected",
			maxBytes: "0",
			wantErr:  true,
		},
		{
			name:     "negative override is rejected",
			maxBytes: "-1",
			wantErr:  true,
		},
		{
			name:     "non integer override is rejected",
			maxBytes: "1.5",
			wantErr:  true,
		},
		{
			name:     "overflowing override is rejected",
			maxBytes: "9223372036854775808",
			wantErr:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, requested, err := LoadConfig(func(key string) string {
				switch key {
				case "JIRA_BASE_URL":
					return "https://jira.internal.example.com/jira"
				case "JIRA_MAX_ATTACHMENT_BYTES":
					return tt.maxBytes
				default:
					return ""
				}
			}, config.Shared{})

			if tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), "JIRA_MAX_ATTACHMENT_BYTES") {
					t.Fatalf("error=%v, want JIRA_MAX_ATTACHMENT_BYTES validation error", err)
				}
				return
			}
			if err != nil || !requested {
				t.Fatalf("requested=%v err=%v", requested, err)
			}
			if got := int64(cfg.attachmentMaxBytes); got != tt.want {
				t.Fatalf("attachmentMaxBytes=%d, want %d", got, tt.want)
			}
		})
	}
}

func TestModuleAttachmentMaxBytesOverrideAppliesBeforeUploadDecodeAndNetwork(t *testing.T) {
	tests := []struct {
		name             string
		contentBase64    string
		wantSuccess      bool
		wantPreDecodeErr bool
	}{
		{
			name:          "decoded size under configured max succeeds",
			contentBase64: base64.StdEncoding.EncodeToString([]byte("ab")),
			wantSuccess:   true,
		},
		{
			name:          "decoded size at configured max succeeds",
			contentBase64: base64.StdEncoding.EncodeToString([]byte("abc")),
			wantSuccess:   true,
		},
		{
			name:          "decoded size over configured max is rejected before network",
			contentBase64: base64.StdEncoding.EncodeToString([]byte("abcd")),
		},
		{
			name:             "oversize malformed base64 is rejected before decode",
			contentBase64:    base64.StdEncoding.EncodeToString([]byte("abcd")) + "!",
			wantPreDecodeErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("[]"))
			}))
			t.Cleanup(server.Close)

			env := map[string]string{
				"JIRA_BASE_URL":             server.URL,
				"JIRA_API_VERSION":          "10.7",
				"JIRA_ACCESS_TOKEN":         "fixture-t08-access-token",
				"JIRA_MAX_ATTACHMENT_BYTES": "3",
			}
			module := NewModule(func(key string) string { return env[key] })
			if err := module.ValidateStaticConfig(config.Shared{}); err != nil {
				t.Fatalf("ValidateStaticConfig: %v", err)
			}
			if module.v10Svc == nil {
				t.Fatal("10.7 service was not configured")
			}

			out := module.v10Svc.AddIssueAttachment(context.Background(), v10_7.AddIssueAttachmentInput{
				IssueIDOrKey:  "PROJ-1",
				Filename:      "report.txt",
				ContentBase64: tt.contentBase64,
			})
			if tt.wantSuccess {
				if !out.Success {
					t.Fatalf("out=%+v, want successful upload at max", out)
				}
				if requests != 1 {
					t.Fatalf("requests=%d, want one upload request", requests)
				}
				return
			}
			if out.Success || out.Error == nil || out.Error.Code != "VALIDATION_ERROR" {
				t.Fatalf("out=%+v, want validation failure", out)
			}
			if requests != 0 {
				t.Fatalf("oversize upload sent %d requests", requests)
			}
			if tt.wantPreDecodeErr && strings.Contains(out.Error.Message, "valid base64") {
				t.Fatalf("oversize malformed input was decoded before size validation: %q", out.Error.Message)
			}
		})
	}
}
