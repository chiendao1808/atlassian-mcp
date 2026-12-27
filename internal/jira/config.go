package jira

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/chiendao1808/atlassian-mcp/internal/config"
)

const defaultAttachmentMaxBytes int64 = 104857600

// APIVersion selects the Jira implementation registered for this process.
type APIVersion string

const (
	// APIVersionLegacy preserves the current Jira Basic Auth/session implementation.
	APIVersionLegacy APIVersion = "legacy"
	// APIVersion10_7 selects the Jira Data Center 10.7 implementation.
	APIVersion10_7 APIVersion = "10.7"
)

// Config contains static Jira settings that are safe to validate at startup.
type Config struct {
	BaseURL            *url.URL
	CAFile             string
	APIVersion         APIVersion
	attachmentMaxBytes int64
	accessToken        string
}

// LoadConfig parses Jira static configuration without making network requests.
func LoadConfig(getenv func(string) string, shared config.Shared) (Config, bool, error) {
	rawBase := strings.TrimSpace(getenv("JIRA_BASE_URL"))
	if rawBase == "" {
		return Config{}, false, nil
	}
	// Trimmed as text, because a change of the parsed path would lose its escapes. The end of a query
	// or fragment stays, so that the check below still refuses it.
	if !strings.ContainsAny(rawBase, "?#") {
		rawBase = strings.TrimRight(rawBase, "/")
	}
	u, err := url.Parse(rawBase)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return Config{}, true, fmt.Errorf("JIRA_BASE_URL must be an http or https URL")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return Config{}, true, fmt.Errorf("JIRA_BASE_URL must not include query or fragment")
	}
	ca := strings.TrimSpace(getenv("JIRA_CA_FILE"))
	if shared.TLSVerify && ca != "" {
		if _, err := os.Stat(ca); err != nil {
			return Config{}, true, fmt.Errorf("JIRA_CA_FILE is not readable")
		}
	}
	attachmentMaxBytes, err := parseAttachmentMaxBytes(getenv("JIRA_MAX_ATTACHMENT_BYTES"))
	if err != nil {
		return Config{}, true, err
	}

	apiVersion := APIVersion(strings.TrimSpace(getenv("JIRA_API_VERSION")))
	if apiVersion == "" {
		apiVersion = APIVersionLegacy
	}
	switch apiVersion {
	case APIVersionLegacy:
		return Config{BaseURL: u, CAFile: ca, APIVersion: apiVersion, attachmentMaxBytes: attachmentMaxBytes}, true, nil
	case APIVersion10_7:
		accessToken := strings.TrimSpace(getenv("JIRA_ACCESS_TOKEN"))
		if accessToken == "" {
			return Config{}, true, fmt.Errorf("JIRA_ACCESS_TOKEN is required when JIRA_API_VERSION is 10.7")
		}
		return Config{BaseURL: u, CAFile: ca, APIVersion: apiVersion, attachmentMaxBytes: attachmentMaxBytes, accessToken: accessToken}, true, nil
	default:
		return Config{}, true, fmt.Errorf("JIRA_API_VERSION must be one of: legacy, 10.7")
	}
}

// parseAttachmentMaxBytes returns the configured per-file upload ceiling in bytes.
// A blank value means "use the static default"; non-positive, malformed, or
// overflowing overrides fail static config before Jira tools are registered.
func parseAttachmentMaxBytes(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return defaultAttachmentMaxBytes, nil
	}
	maxBytes, err := strconv.ParseInt(value, 10, 64)
	if err != nil || maxBytes <= 0 {
		return 0, fmt.Errorf("JIRA_MAX_ATTACHMENT_BYTES must be a positive decimal byte count")
	}
	return maxBytes, nil
}
