package setup

import (
	"errors"
	"io/fs"
	"runtime"
	"slices"
	"strings"

	"github.com/chiendao1808/atlassian-mcp/internal/bitbucket"
	"github.com/chiendao1808/atlassian-mcp/internal/config"
	"github.com/chiendao1808/atlassian-mcp/internal/confluence"
	"github.com/chiendao1808/atlassian-mcp/internal/jira"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/console"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/registration"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/storage"
)

const (
	jiraName       = "Jira"
	confluenceName = "Confluence"
	bitbucketName  = "Bitbucket"

	tokenVersion  = "10.7"
	legacyVersion = "legacy"
	savedMask     = "****"
	none          = "none"
	byName        = "atlassian-mcp setup"
	onWindows     = runtime.GOOS == "windows"
)

var (
	// errBack returns to step 1 with all values kept.
	errBack = errors.New("change settings")
	// errReported ends setup with exit code 1 after the reason was printed.
	errReported = errors.New("setup failed")
	// errPartial ends setup with exit code 130 after the finished and open writes were listed.
	errPartial = errors.New("setup was canceled while saving")
)

type signInState int

const (
	pending   signInState = iota
	signedIn              // the server accepted the credential
	unchecked             // the user continued after a failed check
	skipped               // the user left the credential out
)

// product is one Atlassian server and its credential. An empty url means that it is not used.
type product struct {
	name    string
	url     string
	version string // Jira only
	key     string // Bitbucket only
	caFile  string

	username string
	secret   string
	account  string // user name from the last successful sign-in with this credential
	stored   bool   // the credential comes from the settings file
	replace  bool   // ask for a new secret although one is held
	noOffer  bool   // do not offer a credential from the environment
	warned   bool   // the password warning was shown
	state    signInState

	// saved is the product as in the settings file, to restore the credential of the saved address.
	// It is nil once the server rejected that credential or the user removed it.
	saved *product
}

func (p *product) usesToken() bool {
	return p.name == bitbucketName || p.name == jiraName && p.version == tokenVersion
}

// lacksToken reports whether the server will disable this product until setup saves a token.
func (p *product) lacksToken() bool {
	return p.usesToken() && p.secret == ""
}

func (p *product) secretName() string {
	if p.usesToken() {
		return "token"
	}
	return "password"
}

// bind changes the address or Jira version. It reports whether that dropped a secret, because a
// secret must never go to a server that it was not entered for.
func (p *product) bind(address, version string) (dropped bool) {
	same := p.url == address || p.url != "" && address != "" && sameServer(p.url, address)
	p.url = address
	if same && p.version == version {
		return false
	}
	had := p.secret != ""
	p.version = version
	p.username, p.secret, p.account, p.stored, p.replace = "", "", "", false, false
	p.state = pending
	p.noOffer = p.noOffer || had
	if p.saved != nil && address != "" && p.saved.version == version && sameServer(p.saved.url, address) {
		p.username, p.secret, p.stored = p.saved.username, p.saved.secret, p.saved.stored
	}
	return had && address != "" && p.secret == ""
}

func (p *product) setSecret(secret string) {
	p.secret, p.account, p.stored, p.replace = secret, "", false, false
}

// recheck makes step 2 check a held credential again.
func (p *product) recheck() {
	if p.state != skipped {
		p.state = pending
	}
}

type session struct {
	*system
	*console.Terminal

	jira, confluence, bitbucket *product
	tlsVerify                   bool
	base                        config.File // settings that setup keeps but never asks for
	maxAttachmentBytes          *int64

	hadFile bool // a settings file exists
	loaded  bool // and setup could read it
	started bool // the template question was asked

	warned         bool // the plain text warning was shown
	jiraRejections int

	bitbucketUser   string
	bitbucketChosen bool // typed or saved, so no suggestion replaces it

	detected, selected []registration.Agent
	agentsChosen       bool
	project            string // empty for user scope
}

func (s *session) products() []*product {
	var used []*product
	for _, p := range []*product{s.jira, s.confluence, s.bitbucket} {
		if p.url != "" {
			used = append(used, p)
		}
	}
	return used
}

func (s *session) dialogue() error {
	s.Printf("atlassian-mcp setup\nPress Enter to accept what is shown. Press Ctrl+C to stop.\n\n")
	if err := s.load(); err != nil {
		return err
	}
	for {
		err := s.stepSettings()
		if err == nil {
			err = s.stepSignIn()
		}
		if err == nil {
			err = s.stepAgents()
		}
		if !errors.Is(err, errBack) {
			return err
		}
	}
}

// load reads the settings of an earlier setup. It checks the folder now, so that nobody types a
// credential that setup could not save safely.
func (s *session) load() error {
	exists, err := s.store.Check()
	if err != nil {
		return s.reportStore(err)
	}
	s.hadFile = exists
	s.detected = s.agents.Detect()
	s.selected = slices.Clone(s.detected)
	if !exists {
		return nil
	}
	file, err := s.store.Load()
	if errors.Is(err, storage.ErrSettingsChanged) {
		return s.reportStore(err)
	}
	if err != nil {
		s.Printf("Cannot read your saved settings:\n  %s\n", s.store.Path())
		var unreadable *fs.PathError
		if errors.As(err, &unreadable) {
			s.Printf("Setup will not change this file. Make sure that you can read it, then run setup again.\n")
			return errReported
		}
		s.Printf("  1. Stop. Do not change the file.\n  2. Start again. The file is replaced when you save.\n")
		if n, err := s.Choose("Choose [1]: ", 2, 1); err != nil {
			return err
		} else if n == 1 {
			s.printStopped()
			return errReported
		}
		s.Printf("\n")
		return nil
	}
	s.loaded = true
	s.useFile(file)
	return nil
}

func (s *session) useFile(f *config.File) {
	s.base = config.File{LogLevel: f.LogLevel, ConnectTimeout: f.ConnectTimeout, RequestTimeout: f.RequestTimeout, MaxResponseBytes: f.MaxResponseBytes}
	s.tlsVerify = f.TLSVerify != nil && *f.TLSVerify
	if f.Jira != nil {
		p := s.jira
		p.url, p.version, p.caFile = f.Jira.URL, f.Jira.APIVersion, f.Jira.CAFile
		if p.usesToken() {
			p.secret = strings.TrimSpace(f.Jira.Token)
		} else {
			p.username, p.secret = f.Jira.Username, f.Jira.Password
		}
		s.maxAttachmentBytes = f.Jira.MaxAttachmentBytes
		if s.maxAttachmentBytes != nil && *s.maxAttachmentBytes <= 0 {
			s.maxAttachmentBytes = nil
			s.Printf("The saved \"jira.maxAttachmentBytes\" is not valid. Setup removes it.\n\n")
		}
	}
	if f.Confluence != nil {
		p := s.confluence
		p.url, p.caFile, p.username, p.secret = f.Confluence.URL, f.Confluence.CAFile, f.Confluence.Username, f.Confluence.Password
	}
	if f.Bitbucket != nil {
		p := s.bitbucket
		p.url, p.key, p.caFile, p.secret = f.Bitbucket.URL, f.Bitbucket.ProjectKey, f.Bitbucket.CAFile, strings.TrimSpace(f.Bitbucket.Token)
		s.bitbucketUser, s.bitbucketChosen = f.Bitbucket.UserSlug, true
	}
	for _, p := range s.products() {
		if strings.TrimSpace(p.username) == "" && !p.usesToken() {
			p.username, p.secret = "", ""
		}
		p.stored = p.username != "" || p.secret != ""
		saved := *p
		p.saved = &saved
	}
}

// file builds the document that setup saves.
func (s *session) file() *config.File {
	f := s.base
	f.Version = config.FileVersion
	f.TLSVerify = &s.tlsVerify
	if p := s.jira; p.url != "" {
		f.Jira = &config.Jira{URL: p.url, APIVersion: p.version, CAFile: p.caFile, MaxAttachmentBytes: s.maxAttachmentBytes}
		if p.usesToken() {
			f.Jira.Token = p.secret
		} else {
			f.Jira.Username, f.Jira.Password = p.username, p.secret
		}
	}
	if p := s.confluence; p.url != "" {
		f.Confluence = &config.Confluence{URL: p.url, Username: p.username, Password: p.secret, CAFile: p.caFile}
	}
	if p := s.bitbucket; p.url != "" {
		f.Bitbucket = &config.Bitbucket{URL: p.url, ProjectKey: p.key, Token: p.secret, UserSlug: s.bitbucketUser, CAFile: p.caFile}
	}
	return &f
}

// validate applies every rule that the server applies at startup, except that a token may be
// missing. A missing token would hide the other errors of its module, so a copy gets a placeholder.
func validate(original *config.File) error {
	const placeholder = "placeholder"
	checked := *original
	f := &checked
	if f.Jira != nil && f.Jira.APIVersion == tokenVersion && strings.TrimSpace(f.Jira.Token) == "" {
		withToken := *f.Jira
		withToken.Token = placeholder
		f.Jira = &withToken
	}
	if f.Bitbucket != nil && strings.TrimSpace(f.Bitbucket.Token) == "" {
		withToken := *f.Bitbucket
		withToken.Token = placeholder
		f.Bitbucket = &withToken
	}
	if problems := f.ModuleErrors(); len(problems) > 0 {
		return problems[0]
	}
	shared, _, err := config.LoadShared(f.Lookup)
	if err != nil {
		return err
	}
	_, _, jiraErr := jira.LoadConfig(f.Lookup, shared)
	_, _, confluenceErr := confluence.LoadConfig(f.Lookup, shared)
	_, _, bitbucketErr := bitbucket.LoadConfig(f.Lookup, shared)
	return errors.Join(jiraErr, confluenceErr, bitbucketErr)
}
