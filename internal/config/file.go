package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf8"
)

// FileVersion is the only supported version of the settings file and the team template.
const FileVersion = 1

// ErrTemplateSecret marks a team template that contains a token or password field.
var ErrTemplateSecret = errors.New("is not allowed")

var errInvalidJSON = errors.New("it is not valid JSON")

// File is the personal settings file, or a team template with only its shared fields set.
// Pointers separate an absent setting from false or zero. An empty string means absent.
type File struct {
	Version          int         `json:"version"`
	TLSVerify        *bool       `json:"tlsVerify,omitempty"`
	LogLevel         string      `json:"logLevel,omitempty"`
	ConnectTimeout   string      `json:"connectTimeout,omitempty"`
	RequestTimeout   string      `json:"requestTimeout,omitempty"`
	MaxResponseBytes *int64      `json:"maxResponseBytes,omitempty"`
	Jira             *Jira       `json:"jira,omitempty"`
	Confluence       *Confluence `json:"confluence,omitempty"`
	Bitbucket        *Bitbucket  `json:"bitbucket,omitempty"`
}

// Jira holds a token for API version 10.7, or an optional user name and password for legacy.
type Jira struct {
	URL                string `json:"url"`
	APIVersion         string `json:"apiVersion"`
	Token              string `json:"token,omitempty"`
	Username           string `json:"username,omitempty"`
	Password           string `json:"password,omitempty"`
	CAFile             string `json:"caFile,omitempty"`
	MaxAttachmentBytes *int64 `json:"maxAttachmentBytes,omitempty"`
}

// Confluence holds Confluence settings. The user name and password are optional.
type Confluence struct {
	URL      string `json:"url"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	CAFile   string `json:"caFile,omitempty"`
}

// Bitbucket holds Bitbucket settings. The user slug is optional.
type Bitbucket struct {
	URL        string `json:"url"`
	ProjectKey string `json:"projectKey"`
	Token      string `json:"token"`
	UserSlug   string `json:"userSlug,omitempty"`
	CAFile     string `json:"caFile,omitempty"`
}

// FieldError names a rejected field, such as "jira.url". It never contains the rejected value.
type FieldError struct {
	Field  string
	Reason string
}

func (e FieldError) Error() string { return fmt.Sprintf("%q %s", e.Field, e.Reason) }

// LoadFile reads the personal settings file. Structural errors and invalid shared settings fail
// the load. Bad module values do not: see ModuleErrors.
func LoadFile(path string) (*File, error) {
	f, err := readDocument(path, false)
	if err != nil {
		return nil, err
	}
	if _, _, err := LoadShared(f.Lookup); err != nil {
		// LoadShared names environment variables; the user of a file knows only its fields.
		return nil, errors.New(sharedFieldNames.Replace(err.Error()))
	}
	return f, nil
}

var sharedFieldNames = strings.NewReplacer(
	"ATLASSIAN_TLS_VERIFY", `"tlsVerify"`,
	"ATLASSIAN_CONNECT_TIMEOUT", `"connectTimeout"`,
	"ATLASSIAN_REQUEST_TIMEOUT", `"requestTimeout"`,
	"ATLASSIAN_MAX_RESPONSE_BYTES", `"maxResponseBytes"`,
)

// LoadTemplate reads a team template. It accepts only the shared connection fields. Any of them may
// be absent, but one invalid value rejects the whole template.
func LoadTemplate(path string) (*File, error) {
	f, err := readDocument(path, true)
	if err != nil {
		return nil, err
	}
	var p problems
	if f.Jira != nil {
		if f.Jira.URL != "" {
			p.checkURL("jira.url", f.Jira.URL)
		}
		if f.Jira.APIVersion != "" {
			p.checkJiraVersion(f.Jira.APIVersion)
		}
	}
	if f.Confluence != nil && f.Confluence.URL != "" {
		p.checkURL("confluence.url", f.Confluence.URL)
	}
	if f.Bitbucket != nil && f.Bitbucket.URL != "" {
		p.checkURL("bitbucket.url", f.Bitbucket.URL)
	}
	if len(p) > 0 {
		return nil, p[0]
	}
	return f, nil
}

// ModuleErrors reports the bad values that make Lookup hide a whole module. It covers the rules
// of the file format; each module's LoadConfig still checks limits and CA files through Lookup.
func (f *File) ModuleErrors() []FieldError {
	return append(append(f.Jira.problems(), f.Confluence.problems()...), f.Bitbucket.problems()...)
}

// Lookup answers the variable names used by LoadShared and the modules from this file only.
// Anything absent, including every name of a module with errors, is empty: the environment is
// never consulted, so credentials of two sources cannot mix.
func (f *File) Lookup(name string) string {
	switch name {
	case "ATLASSIAN_TLS_VERIFY":
		if f.TLSVerify != nil {
			return strconv.FormatBool(*f.TLSVerify)
		}
		return ""
	case "ATLASSIAN_LOG_LEVEL":
		return f.LogLevel
	case "ATLASSIAN_CONNECT_TIMEOUT":
		return f.ConnectTimeout
	case "ATLASSIAN_REQUEST_TIMEOUT":
		return f.RequestTimeout
	case "ATLASSIAN_MAX_RESPONSE_BYTES":
		return formatInt(f.MaxResponseBytes)
	}
	switch {
	case strings.HasPrefix(name, "JIRA_"):
		return f.Jira.lookup(name)
	case strings.HasPrefix(name, "CONFLUENCE_"):
		return f.Confluence.lookup(name)
	case strings.HasPrefix(name, "BITBUCKET_"):
		return f.Bitbucket.lookup(name)
	}
	return ""
}

func (j *Jira) lookup(name string) string {
	if j == nil || len(j.problems()) > 0 {
		return ""
	}
	switch name {
	case "JIRA_BASE_URL":
		return j.URL
	case "JIRA_API_VERSION":
		return j.APIVersion
	case "JIRA_ACCESS_TOKEN":
		return j.Token
	case "JIRA_USERNAME":
		return j.Username
	case "JIRA_PASSWORD":
		return j.Password
	case "JIRA_CA_FILE":
		return j.CAFile
	case "JIRA_MAX_ATTACHMENT_BYTES":
		return formatInt(j.MaxAttachmentBytes)
	}
	return ""
}

func (c *Confluence) lookup(name string) string {
	if c == nil || len(c.problems()) > 0 {
		return ""
	}
	switch name {
	case "CONFLUENCE_BASE_URL":
		return c.URL
	case "CONFLUENCE_USERNAME":
		return c.Username
	case "CONFLUENCE_PASSWORD":
		return c.Password
	case "CONFLUENCE_CA_FILE":
		return c.CAFile
	}
	return ""
}

func (b *Bitbucket) lookup(name string) string {
	if b == nil || len(b.problems()) > 0 {
		return ""
	}
	switch name {
	case "BITBUCKET_BASE_URL":
		return b.URL
	case "BITBUCKET_PROJECT_KEY":
		return b.ProjectKey
	case "BITBUCKET_BEARER_TOKEN":
		return b.Token
	case "BITBUCKET_USER_SLUG":
		return b.UserSlug
	case "BITBUCKET_CA_FILE":
		return b.CAFile
	}
	return ""
}

func formatInt(v *int64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatInt(*v, 10)
}

type problems []FieldError

func (p *problems) add(bad bool, field, reason string) {
	if bad {
		*p = append(*p, FieldError{Field: field, Reason: reason})
	}
}

func (p *problems) checkURL(field, raw string) {
	u, err := url.Parse(raw)
	lower := strings.ToLower(raw)
	switch {
	case !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "http://"):
		p.add(true, field, "must start with https:// or http://")
	case err != nil || u.Hostname() == "":
		p.add(true, field, "is not a valid URL")
	case u.User != nil || strings.ContainsAny(raw, "?#"):
		p.add(true, field, "must not include a user name, query or fragment")
	}
}

func (p *problems) checkJiraVersion(version string) {
	p.add(version != "10.7" && version != "legacy", "jira.apiVersion", `must be "10.7" or "legacy"`)
}

func (j *Jira) problems() []FieldError {
	if j == nil {
		return nil
	}
	var p problems
	p.checkURL("jira.url", j.URL)
	p.checkJiraVersion(j.APIVersion)
	switch j.APIVersion {
	case "10.7":
		p.add(blank(j.Token), "jira.token", "is required")
		p.add(j.Username != "", "jira.username", "is only for legacy Jira")
		p.add(j.Password != "", "jira.password", "is only for legacy Jira")
	case "legacy":
		p.add(j.Token != "", "jira.token", "is only for Jira 10.7")
		p.add(j.Password != "" && blank(j.Username), "jira.username", "is required with a password")
	}
	return p
}

func (c *Confluence) problems() []FieldError {
	if c == nil {
		return nil
	}
	var p problems
	p.checkURL("confluence.url", c.URL)
	p.add(c.Password != "" && blank(c.Username), "confluence.username", "is required with a password")
	return p
}

func (b *Bitbucket) problems() []FieldError {
	if b == nil {
		return nil
	}
	var p problems
	p.checkURL("bitbucket.url", b.URL)
	p.add(blank(b.ProjectKey), "bitbucket.projectKey", "is required")
	p.add(blank(b.Token), "bitbucket.token", "is required")
	return p
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }

func readDocument(path string, template bool) (*File, error) {
	path, err := expandHome(path)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return decodeDocument(data, template)
}

// expandHome replaces a leading ~/ itself, because agents start the server without a shell.
func expandHome(path string) (string, error) {
	if path == "" {
		return "", errors.New("the file path must not be empty")
	}
	if !strings.HasPrefix(path, "~/") && !(runtime.GOOS == "windows" && strings.HasPrefix(path, `~\`)) {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home directory: %w", err)
	}
	return filepath.Join(home, path[2:]), nil
}

func decodeDocument(data []byte, template bool) (*File, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("it is not valid UTF-8")
	}
	// json.Valid also rejects content after the first value.
	if !json.Valid(data) {
		return nil, errInvalidJSON
	}
	// Check the version first: a newer document may have fields that this program does not know.
	var top map[string]json.RawMessage
	if json.Unmarshal(data, &top) != nil {
		return nil, errors.New("it must contain one JSON object")
	}
	version, ok := top["version"]
	if !ok {
		return nil, FieldError{"version", "is required"}
	}
	f := &File{}
	if err := decodeValue("version", version, &f.Version); err != nil {
		return nil, err
	}
	if f.Version != FileVersion {
		return nil, errors.New("its version is not supported. Update atlassian-mcp first")
	}
	if err := decodeObject(data, "", template, f.fields(template)); err != nil {
		return nil, err
	}
	return f, nil
}

// The fields methods list the exact names a document may use. Each target is a pointer to the
// setting, or a function that decodes a module.

func (f *File) fields(template bool) map[string]any {
	fields := map[string]any{
		"version":   &f.Version,
		"tlsVerify": &f.TLSVerify,
		"jira": func(raw json.RawMessage) error {
			f.Jira = &Jira{}
			return decodeObject(raw, "jira.", template, f.Jira.fields(template))
		},
		"confluence": func(raw json.RawMessage) error {
			f.Confluence = &Confluence{}
			return decodeObject(raw, "confluence.", template, f.Confluence.fields(template))
		},
		"bitbucket": func(raw json.RawMessage) error {
			f.Bitbucket = &Bitbucket{}
			return decodeObject(raw, "bitbucket.", template, f.Bitbucket.fields(template))
		},
	}
	if !template {
		fields["logLevel"] = &f.LogLevel
		fields["connectTimeout"] = &f.ConnectTimeout
		fields["requestTimeout"] = &f.RequestTimeout
		fields["maxResponseBytes"] = &f.MaxResponseBytes
	}
	return fields
}

func (j *Jira) fields(template bool) map[string]any {
	fields := map[string]any{"url": &j.URL, "apiVersion": &j.APIVersion}
	if !template {
		fields["token"] = &j.Token
		fields["username"] = &j.Username
		fields["password"] = &j.Password
		fields["caFile"] = &j.CAFile
		fields["maxAttachmentBytes"] = &j.MaxAttachmentBytes
	}
	return fields
}

func (c *Confluence) fields(template bool) map[string]any {
	fields := map[string]any{"url": &c.URL}
	if !template {
		fields["username"] = &c.Username
		fields["password"] = &c.Password
		fields["caFile"] = &c.CAFile
	}
	return fields
}

func (b *Bitbucket) fields(template bool) map[string]any {
	fields := map[string]any{"url": &b.URL, "projectKey": &b.ProjectKey}
	if !template {
		fields["token"] = &b.Token
		fields["userSlug"] = &b.UserSlug
		fields["caFile"] = &b.CAFile
	}
	return fields
}

// decodeObject reads names itself because encoding/json accepts duplicates and other letter case.
func decodeObject(data json.RawMessage, prefix string, template bool, fields map[string]any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	if start, err := dec.Token(); err != nil || start != json.Delim('{') {
		return FieldError{strings.TrimSuffix(prefix, "."), "must be an object"}
	}
	seen := make(map[string]bool, len(fields))
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return errInvalidJSON
		}
		name, _ := token.(string)
		field := prefix + name
		target, known := fields[name]
		if !known {
			if template && (name == "token" || name == "password") {
				return fmt.Errorf("%q %w", field, ErrTemplateSecret)
			}
			return fmt.Errorf("unknown field %q", field)
		}
		if seen[name] {
			return FieldError{field, "appears more than once"}
		}
		seen[name] = true
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return errInvalidJSON
		}
		if decodeModule, ok := target.(func(json.RawMessage) error); ok {
			if err := decodeModule(raw); err != nil {
				return err
			}
			continue
		}
		if err := decodeValue(field, raw, target); err != nil {
			return err
		}
		// An empty shared or template value would silently mean "use the default".
		// Module values may be empty; ModuleErrors decides which are required.
		if s, ok := target.(*string); ok && blank(*s) && (template || prefix == "") {
			return FieldError{field, "must not be empty"}
		}
	}
	return nil
}

// decodeValue drops the encoding/json error, which can quote the rejected value.
func decodeValue(field string, raw json.RawMessage, target any) error {
	if string(raw) == "null" {
		return FieldError{field, "must not be null"}
	}
	if json.Unmarshal(raw, target) != nil {
		return FieldError{field, "has the wrong type"}
	}
	return nil
}
