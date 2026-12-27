// Package setup is the interactive "atlassian-mcp setup" command. It asks for the servers, signs
// in, saves the settings in a private file and adds the server to coding agents.
package setup

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/chiendao1808/atlassian-mcp/internal/bitbucket"
	"github.com/chiendao1808/atlassian-mcp/internal/config"
	"github.com/chiendao1808/atlassian-mcp/internal/confluence"
	"github.com/chiendao1808/atlassian-mcp/internal/jira"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/registration"
	"github.com/chiendao1808/atlassian-mcp/internal/transport"
)

const (
	exitDone     = 0
	exitFailed   = 1
	exitCanceled = 130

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

// system holds the surroundings of setup, so that a test can replace each of them.
type system struct {
	home           string
	workDir        string
	executable     string
	getenv         func(string) string // process environment
	userEnv        func(string) string // stored Windows user environment, empty on Linux
	userPath       func() (string, error)
	appendUserPath func(dir string) error
	openConsole    func() (console, error)
	store          store
	agents         *registration.System
}

func newSystem() (*system, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	workDir, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return &system{
		home:           home,
		workDir:        workDir,
		executable:     executable,
		getenv:         os.Getenv,
		userEnv:        userEnv,
		userPath:       userPath,
		appendUserPath: appendUserPath,
		openConsole:    openConsole,
		store:          newFileStore(home),
		agents: &registration.System{
			Home:       home,
			Executable: executable,
			LookPath:   exec.LookPath,
			Claude:     runClaude,
			Replace:    replaceFile,
		},
	}, nil
}

// runClaude starts in the root folder, where no project or local entry can hide the user entry.
func runClaude(ctx context.Context, args ...string) (string, error) {
	path, err := exec.LookPath("claude")
	if err != nil {
		return "", exec.ErrNotFound
	}
	// cmd.exe would read these characters in a batch file argument as syntax.
	if ext := strings.ToLower(filepath.Ext(path)); (ext == ".cmd" || ext == ".bat") && strings.ContainsAny(strings.Join(args, ""), `&|<>^%!"`) {
		return "", errors.New("unsafe argument for a batch file")
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = filepath.VolumeName(path) + string(filepath.Separator)
	detach(cmd)
	output, err := cmd.CombinedOutput()
	return string(output), err
}

// Run starts the dialogue on the controlling terminal and returns the exit code.
func Run(ctx context.Context, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	sys, err := newSystem()
	if err != nil {
		fmt.Fprintln(stderr, "Setup cannot start:", err)
		return exitFailed
	}
	return sys.run(ctx, stderr)
}

func (sys *system) run(ctx context.Context, stderr io.Writer) int {
	con, err := sys.openConsole()
	if errors.Is(err, errCannotHide) {
		fmt.Fprintln(stderr, "Setup cannot hide what you type in this terminal. No settings were saved.")
		return exitFailed
	}
	if err != nil {
		fmt.Fprint(stderr, `Setup needs an interactive terminal. No settings were saved.
On Windows, use PowerShell. In CI, do not run setup: start atlassian-mcp with
environment variables.
`)
		return exitFailed
	}
	defer func() { _ = con.restore() }()

	s := &session{
		system:     sys,
		terminal:   newTerminal(ctx, con),
		jira:       &product{name: jiraName},
		confluence: &product{name: confluenceName},
		bitbucket:  &product{name: bitbucketName},
	}
	err = s.dialogue()
	switch {
	case err == nil:
		return exitDone
	case errors.Is(err, errPartial):
		return exitCanceled
	case errors.Is(err, errCanceled):
		s.printStopped()
		s.printf("To start again, run: %s\n", s.commandHere())
		return exitCanceled
	}
	return exitFailed
}

type signInState int

const (
	pending   signInState = iota
	signedIn              // the server accepted the credential
	unchecked             // the user continued after a failed check
	skipped               // the user signs in later through an agent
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
	*terminal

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
	s.printf("atlassian-mcp setup\nPress Enter to accept what is shown. Press Ctrl+C to stop.\n\n")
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
	exists, err := s.store.check()
	if err != nil {
		return s.reportStore(err)
	}
	s.hadFile = exists
	s.detected = s.agents.Detect()
	s.selected = slices.Clone(s.detected)
	if !exists {
		return nil
	}
	file, err := s.store.load()
	if errors.Is(err, errSettingsChanged) {
		return s.reportStore(err)
	}
	if err != nil {
		s.printf("Cannot read your saved settings:\n  %s\n", s.store.path())
		var unreadable *fs.PathError
		if errors.As(err, &unreadable) {
			s.printf("Setup will not change this file. Make sure that you can read it, then run setup again.\n")
			return errReported
		}
		s.printf("  1. Stop. Do not change the file.\n  2. Start again. The file is replaced when you save.\n")
		if n, err := s.choose("Choose [1]: ", 2, 1); err != nil {
			return err
		} else if n == 1 {
			s.printStopped()
			return errReported
		}
		s.printf("\n")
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
			s.printf("The saved \"jira.maxAttachmentBytes\" is not valid. Setup removes it.\n\n")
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

// validate applies every rule that the server applies at startup.
func validate(f *config.File) error {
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

// Step 1: settings.

type row struct {
	label, value string
	edit         func() error
}

func (s *session) printRows(width int, rows []row) {
	for i, r := range rows {
		s.printf("%s\n", strings.TrimRight(text("%3d. %-*s  %s", i+1, width, r.label, r.value), " "))
	}
}

func (s *session) stepSettings() error {
	title, prompt := "Step 1 of 3: Settings", "Press Enter if they are correct, or type a number to change one: "
	if s.loaded {
		title, prompt = "Step 1 of 3: Settings (saved)", "Press Enter to keep all values, or type a number to change one: "
	}
	if s.started {
		s.printf("\n")
	}
	s.printf("%s\n", title)
	if !s.started && !s.loaded {
		if err := s.askTemplate(); err != nil {
			return err
		}
	}
	s.started = true
	for {
		if err := s.completeSettings(); err != nil {
			return err
		}
		rows := s.settingRows()
		s.printf("\n")
		s.printRows(21, rows)
		if !s.tlsVerify {
			s.printf("Warning: TLS verification is off. Credentials could be stolen on the network.\n")
		}
		for _, p := range s.products() {
			if originOf(p.url).Scheme == "http" {
				s.printf("Warning: The %s URL uses http. Your credentials are sent without encryption.\n", p.name)
			}
		}
		s.printf("Your credentials will be sent to these URLs. Check them now.\n")
		n, err := s.choose(prompt, len(rows), 0)
		if err != nil || n == 0 {
			return err
		}
		if err := rows[n-1].edit(); err != nil {
			return err
		}
	}
}

func (s *session) settingRows() []row {
	var rows []row
	add := func(label, value string, edit func() error) { rows = append(rows, row{label, value, edit}) }
	for _, p := range []*product{s.jira, s.confluence, s.bitbucket} {
		if p.url == "" {
			add(p.name+" URL", "not used", func() error { return s.editURL(p) })
			continue
		}
		add(p.name+" URL", p.url, func() error { return s.editURL(p) })
		switch p.name {
		case jiraName:
			add("Jira version", p.version, func() error { return s.askVersion(p) })
		case bitbucketName:
			add("Bitbucket project key", p.key, func() error { return s.askKey(p) })
		}
		if p.stored && p.username != "" {
			add(p.name+" user name", p.username, func() error { return s.editUsername(p) })
		}
		if p.stored && p.secret != "" {
			add(p.name+" "+p.secretName(), savedMask, func() error { return s.editSecret(p) })
		}
		if s.tlsVerify {
			add(p.name+" CA file", cmp.Or(p.caFile, "system default"), func() error { return s.editCAFile(p) })
		}
	}
	if s.tlsVerify {
		add("TLS verification", "on", s.turnOffTLS)
	} else {
		add("TLS verification", "off", func() error { s.setTLS(true); return nil })
	}
	if s.loaded {
		add("Load a team template", "", s.askTemplate)
	}
	return rows
}

func (s *session) setTLS(verify bool) {
	if s.tlsVerify == verify {
		return
	}
	s.tlsVerify = verify
	for _, p := range s.products() {
		p.recheck()
	}
}

func (s *session) turnOffTLS() error {
	yes, err := s.confirm("Turn off TLS verification? Credentials could be stolen on the network. [y/N]: ", false)
	if yes {
		s.setTLS(false)
	}
	return err
}

func (s *session) askTemplate() error {
	for {
		answer, err := s.line("Team template file (press Enter if you do not have one): ")
		if err != nil || answer == "" {
			return err
		}
		path := s.resolvePath(answer)
		template, err := config.LoadTemplate(path)
		var pathErr *fs.PathError
		switch {
		case err == nil:
			return s.applyTemplate(template)
		case errors.Is(err, fs.ErrNotExist):
			s.printf("File not found: %s\n", path)
		case errors.As(err, &pathErr):
			s.printf("Cannot use this file: it cannot be read.\n")
		default:
			s.printf("Cannot use this file: %s.\n", err.Error())
			if errors.Is(err, config.ErrTemplateSecret) {
				s.printf("A team template must not contain tokens or passwords. Tell the person who sent it.\n")
			}
		}
	}
}

// applyTemplate changes only the fields that the template has.
func (s *session) applyTemplate(f *config.File) error {
	if f.Jira != nil {
		s.rebind(s.jira, cmp.Or(f.Jira.URL, s.jira.url), cmp.Or(f.Jira.APIVersion, s.jira.version))
	}
	if f.Confluence != nil {
		s.rebind(s.confluence, cmp.Or(f.Confluence.URL, s.confluence.url), "")
	}
	if f.Bitbucket != nil {
		s.rebind(s.bitbucket, cmp.Or(f.Bitbucket.URL, s.bitbucket.url), "")
		s.bitbucket.key = cmp.Or(f.Bitbucket.ProjectKey, s.bitbucket.key)
	}
	if f.TLSVerify == nil || *f.TLSVerify == s.tlsVerify {
		return nil
	}
	if *f.TLSVerify {
		s.setTLS(true)
		return nil
	}
	return s.turnOffTLS()
}

// completeSettings asks for every value that is missing or that the server would reject.
func (s *session) completeSettings() error {
	if len(s.products()) == 0 {
		s.printf("Type the address of each product. Press Enter to skip a product.\n")
	}
	for len(s.products()) == 0 {
		for _, p := range []*product{s.jira, s.confluence, s.bitbucket} {
			address, err := s.askURL(text("%s URL: ", p.name), none)
			if err != nil {
				return err
			}
			if address != none {
				p.bind(address, p.version)
			}
			if err := s.completeProduct(p); err != nil {
				return err
			}
		}
		if len(s.products()) == 0 {
			s.printf("Enter at least one URL.\n")
		}
	}
	for _, p := range s.products() {
		if urlProblem(p.url) != "" {
			// Do not show the saved value: it may contain a password.
			s.printf("The saved %s URL is not valid.\n", p.name)
			address, err := s.askURL(text("%s URL (none = do not use %s): ", p.name, p.name), "")
			if err != nil {
				return err
			}
			s.rebind(p, addressOf(address), p.version)
		}
		if err := s.completeProduct(p); err != nil {
			return err
		}
	}
	if len(s.products()) == 0 {
		return s.completeSettings()
	}
	return nil
}

func (s *session) completeProduct(p *product) error {
	if p.url == "" {
		return nil
	}
	if p.name == jiraName && p.version != tokenVersion && p.version != legacyVersion {
		if err := s.askVersion(p); err != nil {
			return err
		}
	}
	if p.name == bitbucketName && strings.TrimSpace(p.key) == "" {
		if err := s.askKey(p); err != nil {
			return err
		}
	}
	if s.tlsVerify && p.caFile != "" && !readableCAFile(p.caFile) {
		s.printf("The CA file for %s cannot be used: %s\n", p.name, p.caFile)
		p.caFile = ""
		return s.editCAFile(p)
	}
	return nil
}

// urlProblem uses the rule of the settings file and returns its reason, or "".
func urlProblem(address string) string {
	f := config.File{Confluence: &config.Confluence{URL: address}}
	if problems := f.ModuleErrors(); len(problems) > 0 {
		return problems[0].Reason
	}
	return ""
}

// askURL returns a valid address or "none". A blank answer gives byDefault, unless that is empty.
func (s *session) askURL(prompt, byDefault string) (string, error) {
	for {
		answer, err := s.line(prompt)
		if err != nil {
			return "", err
		}
		if answer == "" && byDefault != "" {
			return byDefault, nil
		}
		if strings.EqualFold(answer, none) {
			return none, nil
		}
		problem := urlProblem(answer)
		if problem == "" {
			return answer, nil
		}
		s.printf("The URL %s.\n", problem)
	}
}

func addressOf(answer string) string {
	if answer == none {
		return ""
	}
	return answer
}

// rebind tells the user when a changed address or version drops a secret.
func (s *session) rebind(p *product, address, version string) {
	owner, name, what := "The ", p.secretName(), "URL"
	if p.stored {
		owner = "The saved "
	}
	if p.version != version {
		what = "version"
	}
	if p.bind(address, version) {
		s.printf("%s%s %s is for the old %s. You will enter a new one in step 2.\n", owner, p.name, name, what)
	}
}

func (s *session) editURL(p *product) error {
	prompt := text("%s URL (none = do not use %s): ", p.name, p.name)
	if p.url != "" {
		prompt = text("%s URL (none = do not use %s) [%s]: ", p.name, p.name, p.url)
	}
	address, err := s.askURL(prompt, cmp.Or(p.url, none))
	if err != nil {
		return err
	}
	s.rebind(p, addressOf(address), p.version)
	return nil
}

func (s *session) askVersion(p *product) error {
	current := p.version
	if current != legacyVersion {
		current = tokenVersion
	}
	for {
		answer, err := s.line(text("Jira version (10.7 = token, legacy = user name and password) [%s]: ", current))
		if err != nil {
			return err
		}
		switch version := strings.ToLower(cmp.Or(answer, current)); version {
		case tokenVersion, legacyVersion:
			s.rebind(p, p.url, version)
			return nil
		}
		s.printf("Type 10.7 or legacy, or press Enter.\n")
	}
}

func (s *session) askKey(p *product) error {
	prompt := "Bitbucket project key: "
	if p.key != "" {
		prompt = text("Bitbucket project key [%s]: ", p.key)
	}
	for {
		answer, err := s.line(prompt)
		if err != nil {
			return err
		}
		if answer != "" {
			p.key = answer
		}
		if strings.TrimSpace(p.key) != "" {
			return nil
		}
		s.printf("Type the project key, for example APP.\n")
	}
}

func (s *session) editUsername(p *product) error {
	answer, err := s.line(text("%s user name (none = sign in later) [%s]: ", p.name, p.username))
	if err != nil || answer == "" || answer == p.username {
		return err
	}
	if strings.EqualFold(answer, none) {
		p.username, p.secret, p.account, p.state, p.noOffer, p.saved = "", "", "", skipped, true, nil
		return nil
	}
	p.username, p.account, p.state = answer, "", pending
	return nil
}

// editSecret only records the choice. Step 2 asks for the new secret, after the user has
// confirmed the address that receives it.
func (s *session) editSecret(p *product) error {
	if !p.usesToken() {
		s.printf("%s password:\n  1. Keep the saved password\n  2. Enter a new password\n  3. Remove the saved password\n", p.name)
		n, err := s.choose("Choose [1]: ", 3, 1)
		if err != nil {
			return err
		}
		switch n {
		case 1:
			p.replace = false
			return nil
		case 3:
			p.secret, p.account, p.replace, p.state, p.noOffer, p.saved = "", "", false, skipped, true, nil
			return nil
		}
	}
	p.replace, p.state = true, pending
	s.printf("You will enter the new %s %s in step 2.\n", p.name, p.secretName())
	return nil
}

func (s *session) editCAFile(p *product) error {
	for {
		answer, err := s.line(text("%s CA file (none = system default) [%s]: ", p.name, cmp.Or(p.caFile, "system default")))
		if err != nil || answer == "" {
			return err
		}
		path := ""
		if !strings.EqualFold(answer, none) {
			path = s.resolvePath(answer)
		}
		if path == "" || readableCAFile(path) {
			p.caFile = path
			p.recheck()
			return nil
		}
		s.printf("Cannot read a certificate from this file.\n")
	}
}

func readableCAFile(path string) bool {
	_, err := transport.NewHTTPClient(config.Shared{TLSVerify: true}, path)
	return err == nil
}

// resolvePath accepts a relative path, a leading ~ and the quotes of "Copy as path". The result
// is absolute, because agents start the server in another folder.
func (s *session) resolvePath(path string) string {
	if n := len(path); n >= 2 && (path[0] == '"' || path[0] == '\'') && path[n-1] == path[0] {
		path = path[1 : n-1]
	}
	switch {
	case path == "~" || strings.HasPrefix(path, "~/") || onWindows && strings.HasPrefix(path, `~\`):
		path = s.home + string(filepath.Separator) + path[1:]
	case filepath.IsAbs(path):
	case onWindows && (filepath.VolumeName(path) != "" || strings.HasPrefix(path, `\`) || strings.HasPrefix(path, "/")):
		if abs, err := filepath.Abs(path); err == nil {
			return abs
		}
	default:
		path = s.workDir + string(filepath.Separator) + path
	}
	if !onWindows && slices.Contains(strings.Split(path, "/"), "..") {
		// Linux follows a link before "..", but Clean does not. Windows removes ".." first.
		if real, err := filepath.EvalSymlinks(path); err == nil {
			return real
		}
		return path // the system does not find it either
	}
	return filepath.Clean(path)
}

// Step 2: sign in.

func (s *session) stepSignIn() error {
	var open []*product
	asks := false
	for _, p := range s.products() {
		if p.state == pending || p.state == unchecked {
			open = append(open, p)
			asks = asks || p.secret == "" || p.replace
		}
	}
	if len(open) == 0 {
		return nil
	}
	s.printf("\nStep 2 of 3: Sign in\n")
	separate := asks && !s.warned
	if asks {
		s.warnPlainText()
	}
	for i, p := range open {
		if separate || asks && i > 0 {
			s.printf("\n")
		}
		s.printf("%s (%s)\n", p.name, p.url)
		check, err := s.firstCredential(p)
		for err == nil && check {
			check, err = s.check(p)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// warnPlainText runs before the first credential that this setup would add to the file.
func (s *session) warnPlainText() {
	if s.warned {
		return
	}
	s.warned = true
	s.printf(`Warning: Credentials are saved as plain text. Any program you run can read them.
File: %s
What you type or paste shows as *.`, s.store.path())
	if onWindows {
		s.printf(" Right-click to paste.")
	}
	s.printf("\n")
}

// firstCredential reports whether there is a credential to check.
func (s *session) firstCredential(p *product) (bool, error) {
	if p.secret != "" && !p.replace {
		if p.stored {
			s.printf("  Using the saved %s.\n", p.secretName())
		} else {
			s.printf("  Using the %s that you entered.\n", p.secretName())
		}
		return true, nil
	}
	if p.secret == "" && !p.noOffer {
		if accepted, err := s.offerEnvironment(p); err != nil || accepted {
			return accepted, err
		}
	}
	if p.usesToken() {
		return s.askToken(p)
	}
	if !p.replace {
		if known, err := s.askUsername(p); err != nil || !known {
			return false, err
		}
	}
	return s.askPassword(p)
}

func credentialVariables(p *product) (username, secret string) {
	switch {
	case p.name == bitbucketName:
		return "", "BITBUCKET_BEARER_TOKEN"
	case p.name == confluenceName:
		return "CONFLUENCE_USERNAME", "CONFLUENCE_PASSWORD"
	case p.usesToken():
		return "", "JIRA_ACCESS_TOKEN"
	}
	return "JIRA_USERNAME", "JIRA_PASSWORD"
}

// offerEnvironment looks for a credential of the same server. All its values must come from one
// source, so that a password never pairs with the address or user of another one.
func (s *session) offerEnvironment(p *product) (bool, error) {
	userVariable, secretVariable := credentialVariables(p)
	for _, get := range []func(string) string{s.getenv, s.userEnv} {
		address := strings.TrimSpace(get(strings.ToUpper(p.name) + "_BASE_URL"))
		if address == "" || !sameServer(address, p.url) {
			continue
		}
		if version := strings.TrimSpace(get("JIRA_API_VERSION")); p.name == jiraName && version != "" && version != p.version {
			continue
		}
		secret, username, found := get(secretVariable), "", secretVariable
		if p.usesToken() {
			secret = strings.TrimSpace(secret)
		} else {
			username = strings.TrimSpace(get(userVariable))
			found = userVariable + " and " + secretVariable
		}
		if secret == "" || !p.usesToken() && username == "" || !utf8.ValidString(username+secret) {
			continue
		}
		p.noOffer = true
		s.printf("  Found %s in your environment for this URL.\n", found)
		yes, err := s.confirm("  Use it? [Y/n]: ", true)
		if yes && err == nil {
			p.setSecret(secret)
			p.username = username
		}
		return yes, err
	}
	return false, nil
}

func (s *session) printTokenHelp(p *product) {
	if p.name == jiraName {
		s.printf("  Get a token in Jira: your avatar > Profile > Personal access tokens.\n")
		return
	}
	s.printf("  Get a token in Bitbucket: your avatar > Manage account > Personal Access Token.\n" +
		"  To work on pull requests, the token needs Repository write.\n")
}

func (s *session) askToken(p *product) (bool, error) {
	s.warnPlainText()
	s.printTokenHelp(p)
	prompt := "  Token: "
	if p.replace {
		prompt = text("  New %s token (press Enter to keep the saved one): ", p.name)
	}
	secret, err := s.secret(prompt)
	if err != nil {
		return false, err
	}
	if secret = strings.TrimSpace(secret); secret != "" {
		p.setSecret(secret)
		return true, nil
	}
	if p.replace {
		p.replace = false
		return true, nil
	}
	return s.credentialMenu(p)
}

func (s *session) askUsername(p *product) (bool, error) {
	s.warnPlainText()
	suggestion := p.username
	if suggestion == "" && p == s.confluence {
		suggestion = s.jira.account
	}
	prompt := "  User name (press Enter to sign in later): "
	if suggestion != "" {
		prompt = text("  User name (none = sign in later) [%s]: ", suggestion)
	}
	answer, err := s.line(prompt)
	if err != nil {
		return false, err
	}
	p.username = cmp.Or(answer, suggestion)
	if p.username == "" || strings.EqualFold(p.username, none) {
		p.username = ""
		s.skip(p)
		return false, nil
	}
	return true, nil
}

func (s *session) askPassword(p *product) (bool, error) {
	s.warnPlainText()
	s.warnPassword(p)
	prompt := "  Password: "
	if p.replace {
		prompt = text("  New %s password (press Enter to keep the saved one): ", p.name)
	} else {
		s.printf("  Press Enter to leave it out. You then give it to your agent when you sign in.\n")
	}
	secret, err := s.secret(prompt)
	switch {
	case err != nil:
		return false, err
	case secret != "":
		p.setSecret(secret)
	case p.replace:
		p.replace = false
	default:
		s.skip(p)
		return false, nil
	}
	return true, nil
}

func (s *session) warnPassword(p *product) {
	p.warned = true
	s.printf("  Warning: Your password is saved in the same plain text file.\n")
}

func (s *session) skip(p *product) {
	p.setSecret("")
	p.state = skipped
	s.printf("  Not checked. No password is saved.\n")
}

// retrySecret asks for a rejected secret again. Enter opens the other options.
func (s *session) retrySecret(p *product) (bool, error) {
	s.warnPlainText()
	prompt := "  Token (press Enter for other options): "
	if !p.usesToken() {
		if !p.warned {
			s.warnPassword(p)
		}
		prompt = text("  Password for %s (press Enter for other options): ", p.username)
	} else if p == s.bitbucket {
		s.printTokenHelp(p)
	}
	secret, err := s.secret(prompt)
	if err != nil {
		return false, err
	}
	if p.usesToken() {
		secret = strings.TrimSpace(secret)
	}
	if secret != "" {
		p.setSecret(secret)
		return true, nil
	}
	return s.credentialMenu(p)
}

func (s *session) credentialMenu(p *product) (bool, error) {
	if p.usesToken() {
		s.printf("\n  1. Enter the token again\n  2. Change settings\n  3. Stop without saving\n")
		n, err := s.choose("  Choose [1]: ", 3, 1)
		switch {
		case err != nil:
			return false, err
		case n == 2:
			return false, errBack
		case n == 3:
			return false, errCanceled
		}
		return s.retrySecret(p)
	}
	s.printf("\n  1. Enter the password again\n  2. Change the user name\n  3. Continue without a saved password\n" +
		"  4. Change settings\n  5. Stop without saving\n")
	n, err := s.choose("  Choose [1]: ", 5, 1)
	if err != nil {
		return false, err
	}
	switch n {
	case 2:
		if known, err := s.askUsername(p); err != nil || !known {
			return false, err
		}
		return s.askPassword(p)
	case 3:
		s.skip(p)
		return false, nil
	case 4:
		return false, errBack
	case 5:
		return false, errCanceled
	}
	return s.retrySecret(p)
}

// check signs in once and handles the answer. It reports whether to check again.
func (s *session) check(p *product) (bool, error) {
	shared, _, err := config.LoadShared(s.file().Lookup)
	if err != nil {
		return false, err
	}
	s.printf("  Checking ... ")
	result := probe(s.ctx, shared, p)
	if err := s.discard(); err != nil {
		s.printf("\n")
		return false, err
	}
	switch result.outcome {
	case verified:
		p.state = signedIn
		if p == s.bitbucket {
			s.printf("Connected.\n")
			return false, nil
		}
		p.account = result.user
		s.printf("Signed in as %s.\n", result.user)
		return false, nil
	case rejected:
		return s.handleRejected(p, result.status)
	case redirected:
		return s.handleRedirect(p, result.target)
	case untrusted:
		return s.handleUntrusted(p)
	case unreachable:
		s.printf("Could not reach %s.\n  Is your VPN on?\n", p.url)
	default:
		s.printf("%s gave an unexpected answer (%d).\n  Use the base address only, without a page path.\n", p.name, result.status)
	}
	s.printf("  1. Try again\n  2. Continue without checking\n  3. Change settings\n")
	n, err := s.choose("  Choose [1]: ", 3, 1)
	switch {
	case err != nil:
		return false, err
	case n == 2:
		p.state = unchecked
		return false, nil
	case n == 3:
		return false, errBack
	}
	return true, nil
}

func (s *session) handleRejected(p *product, status int) (bool, error) {
	code := ""
	if status != 0 {
		code = " (" + strconv.Itoa(status) + ")"
	}
	if p.usesToken() {
		s.printf("Rejected%s. The token may be wrong, expired or revoked.\n", code)
	} else {
		s.printf("Rejected%s. The user name or password is wrong.\n", code)
	}
	if p.stored {
		p.saved = nil
	}
	p.setSecret("")
	p.noOffer = true
	if p == s.jira && !p.usesToken() {
		s.jiraRejections++
		if s.jiraRejections >= 2 {
			s.printf("  Jira may block sign-in after several failed tries.\n" +
				"  Sign in to Jira in your browser first, then try again here.\n")
		}
	}
	return s.retrySecret(p)
}

// handleRedirect never offers the target as an answer: it may be a login page or a hostile server.
func (s *session) handleRedirect(p *product, target transport.RedirectError) (bool, error) {
	s.printf(`Stopped. This address redirects to a different one:
    from  %s
    to    %s
  Your %s was not sent to the second address.
  Enter the final base address of %s. Ask your team if you are not sure.
`, showOrigin(originOf(p.url)), showOrigin(target), p.secretName(), p.name)
	answer, err := s.askURL(text("  %s URL (none = do not use %s): ", p.name, p.name), "")
	if err != nil {
		return false, err
	}
	name := p.secretName()
	if p.bind(addressOf(answer), p.version) {
		s.printf("  The URL changed. You will enter the %s again.\n", name)
	}
	return false, errBack
}

func (s *session) handleUntrusted(p *product) (bool, error) {
	s.printf("The server certificate is not trusted.\n")
	for {
		s.printf("  1. Enter a CA file (your IT team can give you this file)\n  2. Try again\n"+
			"  3. Continue without checking. %s will not work until this is fixed.\n  4. Change settings\n", p.name)
		n, err := s.choose("  Choose [1]: ", 4, 1)
		if err != nil {
			return false, err
		}
		switch n {
		case 2:
			return true, nil
		case 3:
			p.state = unchecked
			return false, nil
		case 4:
			return false, errBack
		}
		for {
			answer, err := s.line(text("  CA file for %s: ", p.name))
			if err != nil {
				return false, err
			}
			if answer == "" {
				break // back to the menu
			}
			if path := s.resolvePath(answer); readableCAFile(path) {
				p.caFile = path
				return true, nil
			}
			s.printf("  Cannot read a certificate from this file.\n")
		}
	}
}

// Step 3: agents.

func (s *session) stepAgents() error {
	if !s.bitbucketChosen {
		s.bitbucketUser = s.jira.account
	}
	s.printf("\nStep 3 of 3: Agents\n")
	if len(s.detected) == 0 && !s.agentsChosen {
		s.printf("No supported agent was found on this computer.\n")
		if err := s.askAgents(); err != nil {
			return err
		}
		s.printf("\n")
	}
	for {
		rows := s.agentRows()
		s.printRows(19, rows)
		var names []string
		for _, p := range s.products() {
			if p.state == unchecked {
				names = append(names, p.name)
			}
		}
		if len(names) == 1 {
			s.printf("Not checked: %s. It may not work until you can reach it.\n", names[0])
		} else if len(names) > 1 {
			s.printf("Not checked: %s. They may not work until you can reach them.\n", strings.Join(names, ", "))
		}
		n, err := s.choose("Press Enter to save, or type a number to change one: ", len(rows), 0)
		if err != nil {
			return err
		}
		if n > 0 {
			if err := rows[n-1].edit(); err != nil {
				return err
			}
			s.printf("\n")
			continue
		}
		changes, err := s.planAgents()
		if err != nil {
			return err
		}
		if changes != nil {
			return s.finish(changes)
		}
	}
}

func (s *session) agentRows() []row {
	agents := cmp.Or(joinAgents(s.selected, ", ", ", "), none)
	if !s.agentsChosen && len(s.selected) > 0 {
		agents += " (found on this computer)"
	}
	scope := "all your projects"
	if s.project != "" {
		scope = "one project only: " + s.project
	}
	rows := []row{{"Agents", agents, s.askAgents}, {"Use in", scope, s.askScope}}
	if s.bitbucket.url != "" {
		user := cmp.Or(s.bitbucketUser, "not set")
		if !s.bitbucketChosen && s.bitbucketUser != "" {
			user += " (from Jira, not checked)"
		}
		rows = append(rows, row{"Bitbucket user", user, s.askBitbucketUser})
	}
	var names []string
	for _, p := range s.products() {
		names = append(names, p.name)
	}
	return append(rows, row{"Connection settings", strings.Join(names, ", "), func() error { return errBack }})
}

func joinAgents(agents []registration.Agent, separator, last string) string {
	joined := ""
	for i, a := range agents {
		if i > 0 && i == len(agents)-1 {
			joined += last
		} else if i > 0 {
			joined += separator
		}
		joined += a.String()
	}
	return joined
}

func (s *session) askAgents() error {
	s.printf("\n")
	var numbers []string
	for i, a := range registration.Agents {
		found := ""
		if slices.Contains(s.detected, a) {
			found = "found"
		}
		s.printf("%s\n", strings.TrimRight(text("%3d. %-11s  %s", i+1, a.String(), found), " "))
		if slices.Contains(s.selected, a) {
			numbers = append(numbers, strconv.Itoa(i+1))
		}
	}
	prompt, current := "Agents to set up, for example 2,3 (none = no agents): ", strings.Join(numbers, ",")
	if current == "" && s.agentsChosen {
		current = none
	}
	if current != "" {
		prompt = text("Agents to set up, for example 2,3 (none = no agents) [%s]: ", current)
	}
	for {
		answer, err := s.line(prompt)
		if err != nil {
			return err
		}
		if answer == "" && current != "" {
			return nil
		}
		selected, ok := parseAgents(answer)
		if !ok {
			s.printf("Type numbers from 1 to %d or names, for example 2,3, or none.\n", len(registration.Agents))
			continue
		}
		before := s.selected
		s.selected, s.agentsChosen = selected, true
		for _, a := range before {
			if !slices.Contains(selected, a) && s.agents.HasEntry(a, s.project) {
				s.printf("%s keeps its current entry. Setup does not remove entries.\n", a.String())
			}
		}
		return nil
	}
}

func parseAgents(answer string) ([]registration.Agent, bool) {
	if strings.EqualFold(answer, none) {
		return nil, true
	}
	var selected []registration.Agent
	for _, word := range strings.Split(answer, ",") {
		word = strings.TrimSpace(word)
		i := slices.IndexFunc(registration.Agents, func(a registration.Agent) bool {
			return strings.EqualFold(word, a.String()) || a == registration.ClaudeCode && strings.EqualFold(word, "claude")
		})
		if n, err := strconv.Atoi(word); err == nil {
			i = n - 1
		}
		if i < 0 || i >= len(registration.Agents) {
			return nil, false
		}
		if !slices.Contains(selected, registration.Agents[i]) {
			selected = append(selected, registration.Agents[i])
		}
	}
	slices.Sort(selected)
	return selected, true
}

func (s *session) askScope() error {
	current := 1
	if s.project != "" {
		current = 2
	}
	s.printf(`Use in:
  1. All your projects (user scope)
  2. One project only (project scope). Setup adds an entry to this project's
     agent files. The new Atlassian entry contains no URL, user name or token.
`)
	n, err := s.choose(text("Choose [%d]: ", current), 2, current)
	if err != nil {
		return err
	}
	if n == 1 {
		s.project = ""
		return nil
	}
	folder := s.project
	if folder == "" && !sameFolder(s.workDir, s.home) {
		folder = s.workDir
	}
	prompt := "Project folder: "
	if folder != "" {
		prompt = text("Project folder [%s]: ", folder)
	}
	for {
		answer, err := s.line(prompt)
		if err != nil {
			return err
		}
		path := folder
		if answer != "" {
			path = s.resolvePath(answer)
		}
		if path == "" {
			s.printf("Type the path of a project folder.\n")
			continue
		}
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			s.printf("Folder not found: %s\n", path)
			continue
		}
		if sameFolder(path, s.home) {
			// Its agent files are the user files, which need the full program path.
			s.printf("This is your home folder. Type the path of a project folder.\n")
			continue
		}
		s.project = path
		return nil
	}
}

func sameFolder(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

func (s *session) askBitbucketUser() error {
	s.printf("The user name is the last part of your Bitbucket profile address: /users/<name>\nIt is used to approve pull requests.\n")
	prompt := "Bitbucket user (none = leave empty): "
	if s.bitbucketUser != "" {
		prompt = text("Bitbucket user (none = leave empty) [%s]: ", s.bitbucketUser)
	}
	answer, err := s.line(prompt)
	if err != nil || answer == "" {
		return err
	}
	s.bitbucketChosen = true
	s.bitbucketUser = answer
	if strings.EqualFold(answer, none) {
		s.bitbucketUser = ""
	}
	return nil
}

// planAgents reads every selected agent before anything is written. It leaves out an agent whose
// file is damaged and then returns nil, so that the user reviews the shorter list.
func (s *session) planAgents() ([]*registration.Change, error) {
	changes := []*registration.Change{}
	var usable []registration.Agent
	for _, a := range s.selected {
		change, err := s.agents.Plan(s.ctx, a, s.project)
		if s.ctx.Err() != nil {
			return nil, errCanceled
		}
		var fileErr *registration.FileError
		if errors.As(err, &fileErr) {
			s.printf("\n%s cannot be set up. %s:\n  %s\nSetup will not change it. Fix the file, then run setup again.\n",
				a.String(), fileErr.Problem, fileErr.Path)
			continue
		}
		if err != nil {
			return nil, err
		}
		usable = append(usable, a)
		changes = append(changes, change)
	}
	if len(usable) < len(s.selected) {
		s.selected = usable
		s.printf("\n")
		return nil, nil
	}
	return changes, nil
}

// finish asks the last questions and then writes: settings, agents, PATH.
func (s *session) finish(changes []*registration.Change) error {
	file := s.file()
	if err := validate(file); err != nil {
		s.printf("Cannot save these settings: %s.\n", err.Error())
		for _, p := range s.products() {
			p.recheck()
		}
		return errBack
	}
	data, err := encodeFile(file)
	if err != nil {
		return err
	}
	accepted := changes[:0]
	for _, c := range changes {
		if c.State == registration.Foreign {
			s.printf("%s already has an \"atlassian\" entry that this tool did not create.\n  File:     %s\n  Program:  %s\n",
				c.Agent.String(), c.Path, c.Program)
			yes, err := s.confirm("Replace it? The old entry will be lost. [y/N]: ", false)
			if err != nil {
				return err
			}
			if !yes {
				s.printf("%s was not changed.\n", c.Agent.String())
				continue
			}
		}
		accepted = append(accepted, c)
	}
	addPath, err := s.askPath(len(accepted) > 0)
	if err != nil {
		return err
	}
	if s.interrupted() {
		return errCanceled
	}
	return s.write(data, accepted, addPath)
}

func encodeFile(f *config.File) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(f)
	return out.Bytes(), err
}

// askPath offers to change the stored PATH on Windows. On Linux setup never edits the profile.
func (s *session) askPath(withAgents bool) (bool, error) {
	if !onWindows {
		return false, nil
	}
	dir := filepath.Dir(s.executable)
	stored, err := s.userPath()
	if err != nil {
		s.printf("Setup cannot read your user PATH and does not change it.\n")
		return false, nil
	}
	if onPath(stored, dir) {
		return false, nil
	}
	if strings.Contains(dir, ";") {
		s.printf("Setup cannot add this folder to your user PATH, because its path contains a semicolon: %s\n", dir)
		return false, nil
	}
	reason := "This lets you run atlassian-mcp by name."
	if s.project != "" && withAgents {
		reason = "Agents in this project cannot start atlassian-mcp without it."
	}
	yes, err := s.confirm(text("Add %s to your user PATH?\n%s [Y/n]: ", dir, reason), true)
	if err == nil && !yes {
		s.printf("PATH was not changed.\n")
	}
	return yes, err
}

func onPath(list, dir string) bool {
	return slices.ContainsFunc(filepath.SplitList(list), func(entry string) bool { return samePathEntry(entry, dir) })
}

func samePathEntry(entry, dir string) bool {
	clean := func(path string) string {
		path = filepath.Clean(strings.Trim(strings.TrimSpace(path), `"`))
		if onWindows {
			path = strings.ToLower(path)
		}
		return path
	}
	return strings.TrimSpace(entry) != "" && clean(entry) == clean(dir)
}

// findByName looks for the first atlassian-mcp on a PATH, as a terminal does, and reports whether
// that is this program.
func (s *session) findByName(list string) (found, mine bool) {
	extensions := []string{""}
	if onWindows {
		extensions = strings.Split(cmp.Or(s.getenv("PATHEXT"), ".COM;.EXE;.BAT;.CMD"), ";")
	}
	for _, dir := range filepath.SplitList(list) {
		if s.hasUsualName() && samePathEntry(dir, filepath.Dir(s.executable)) {
			return true, true
		}
		if dir = strings.TrimSpace(dir); dir == "" && onWindows {
			continue
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(s.workDir, dir)
		}
		for _, extension := range extensions {
			info, err := os.Stat(filepath.Join(dir, "atlassian-mcp"+extension))
			if err != nil || !info.Mode().IsRegular() || !onWindows && info.Mode().Perm()&0o111 == 0 {
				continue
			}
			own, err := os.Stat(s.executable)
			return true, err == nil && os.SameFile(info, own)
		}
	}
	return false, false
}

// nextPath is the PATH of a new terminal, as far as setup can know it.
func (s *session) nextPath() string {
	path := s.getenv("PATH")
	if onWindows {
		if stored, err := s.userPath(); err == nil {
			path += ";" + stored
		}
	}
	return path
}

// failure is an agent that was not registered.
type failure struct {
	change *registration.Change
	err    error
}

// write finishes the current file even after Ctrl+C, then stops and lists the rest.
func (s *session) write(data []byte, changes []*registration.Change, addPath bool) error {
	s.printf("\n")
	var done []string
	var failed []failure
	// stopped ends the write phase after an interrupt. open are the agents that were not tried.
	stopped := func(open []*registration.Change, pathOpen bool) error {
		var left []string
		if len(done) == 0 {
			left = append(left, s.store.path())
		}
		for _, f := range failed {
			left = append(left, f.change.Agent.String())
		}
		for _, c := range open {
			left = append(left, c.Agent.String())
		}
		if pathOpen {
			left = append(left, "PATH")
		}
		return s.reportPartial(done, left)
	}
	if err := s.store.save(data); err != nil {
		var leftover *leftoverError
		if !errors.As(err, &leftover) || leftover.original != nil {
			err = s.reportStore(err)
			if s.interrupted() {
				return stopped(changes, addPath)
			}
			return err
		}
		s.printLeftovers(err)
	}
	done = append(done, s.store.path())
	s.printf("Saved %s\n", s.store.path())

	width := len("Cursor")
	for _, c := range changes {
		width = max(width, len(c.Agent.String()))
	}
	var registered []registration.Agent
	for i, c := range changes {
		if s.interrupted() {
			return stopped(changes[i:], addPath)
		}
		// Not s.ctx: an interrupt must not leave this agent half changed.
		if err := c.Apply(context.WithoutCancel(s.ctx)); err != nil {
			failed = append(failed, failure{c, err})
			s.printf("%-*s  FAILED: %s\n", width, c.Agent.String(), err.Error())
			var command *registration.CommandError
			if errors.As(err, &command) && command.Removed {
				s.printf("Its old \"atlassian\" entry was removed.\n")
			}
			continue
		}
		registered = append(registered, c.Agent)
		done = append(done, c.Agent.String())
		s.printRegistered(width, c)
	}
	pathFailed := false
	if addPath {
		if s.interrupted() {
			return stopped(nil, true)
		}
		if err := s.appendUserPath(filepath.Dir(s.executable)); err != nil {
			pathFailed = true
			s.printf("%-*s  FAILED: your user PATH could not be changed\n", width, "PATH")
		} else {
			done = append(done, "PATH")
			s.printf("%-*s  updated\n", width, "PATH")
		}
	}
	if s.interrupted() {
		return stopped(nil, pathFailed)
	}
	if slices.Contains(registered, registration.OMP) && s.agents.OMPDisabled() {
		s.printf("Warning: OMP has atlassian disabled. To enable it, run in OMP: /mcp enable atlassian\n")
	}
	s.printClosing(registered, failed, pathFailed)
	if len(failed) > 0 || pathFailed {
		return errReported
	}
	return nil
}

func (s *session) printRegistered(width int, c *registration.Change) {
	s.printf("%-*s  registered", width, c.Agent.String())
	if s.project != "" {
		s.printf(" in %s", c.Path)
	}
	if c.State == registration.Legacy || c.State == registration.Foreign {
		s.printf(" (replaced the old entry)")
	}
	s.printf("\n")
	if s.project == "" || c.State == registration.Current {
		return
	}
	s.printf("Before you commit this file, check it for tokens from other tools.\n")
	if c.HadToken {
		s.printf("Removed an old token from %s.\nIf that file was ever committed, revoke the token and create a new one.\n", c.Path)
	}
}

func (s *session) printClosing(registered []registration.Agent, failed []failure, pathFailed bool) {
	dir := filepath.Dir(s.executable)
	command, newTerminal := s.rerunCommand()
	// Agents in a project start the program by name, from the PATH of a new terminal.
	missing := command != byName
	warnProject := missing && s.project != "" && len(registered) > 0
	pathStep := ""
	if warnProject {
		pathStep = s.warnProjectPath(registered, dir)
	} else if missing && !onWindows {
		s.printf("\nTo run atlassian-mcp by name, add this line to your shell profile\n(for example ~/.bashrc), then open a new terminal:\n%s\n", s.exportLine(dir))
	}

	var steps []string
	if len(failed) > 0 || pathFailed {
		s.printf("\nSetup is not complete. Your settings are saved.\n")
		if warnProject {
			steps = append(steps, pathStep)
		}
		for _, f := range failed {
			if f.change.Agent == registration.ClaudeCode && s.project == "" {
				steps = append(steps, "Check that this command works: claude --version")
			} else {
				steps = append(steps, text("Check that you can change this file: %s", f.change.Path))
			}
		}
		again := "Run: "
		if strings.HasPrefix(command, "atlassian-mcp ") {
			again = "Open a new terminal and run: "
		}
		steps = append(steps, again+command+"\n     Press Enter to keep your saved values.")
		s.printSteps(steps)
		if warnProject {
			s.printf("After step 1, close and reopen %s.\n", joinAgents(registered, ", ", " and "))
		} else if len(registered) == 1 {
			s.printf("%s is ready after you close and reopen it.\n", registered[0].String())
		} else if len(registered) > 1 {
			s.printf("%s are ready after you close and reopen them.\n", joinAgents(registered, ", ", " and "))
		}
	} else {
		if len(registered) == 0 {
			s.printf("\nDone.\n")
		} else {
			s.printf("\nDone. Next:\n")
			if warnProject {
				steps = append(steps, pathStep)
			}
			steps = append(steps, "Close and reopen "+joinAgents(registered, ", ", " and ")+".",
				`Ask your agent: "`+s.exampleRequest()+`"`)
			s.printSteps(steps)
		}
		if s.project != "" && len(registered) > 0 {
			s.printf("Teammates who use this project must also install atlassian-mcp.\n")
		}
		if newTerminal {
			s.printf("To change settings later, open a new terminal and run: %s\n", command)
		} else {
			s.printf("To change settings later, run: %s\n", command)
		}
	}
	for _, p := range s.products() {
		if !p.usesToken() && p.secret == "" {
			s.printf("\n%s has no saved password. Ask your agent to sign in to %s, or\nrun setup again to save a password.\n", p.name, p.name)
		}
	}
	s.printOldVariables()
}

func (s *session) exportLine(dir string) string {
	return "  export PATH=\"" + s.homeRelative(dir, "$HOME") + ":$PATH\""
}

// warnProjectPath explains why agents in the project cannot start this program by its name. It
// returns the step that solves this.
func (s *session) warnProjectPath(registered []registration.Agent, dir string) (step string) {
	reason, program := "atlassian-mcp is not on your PATH", "it"
	other, _ := s.findByName(s.nextPath())
	if other {
		reason, program = "Another atlassian-mcp comes first on your PATH", "this one"
	}
	fix, show, step := "you add this line to your shell profile (for example ~/.bashrc)", s.exportLine(dir), "Add the line above, then open a new terminal."
	switch {
	case onWindows && strings.Contains(dir, ";"):
		fix, show, step = "you move this folder to a path without a semicolon", "  "+dir, "Move the folder above, then run setup again."
	case onWindows && other:
		fix, show, step = "this folder comes first on your PATH", "  "+dir, "Put the folder above first on your PATH, then open a new terminal."
	case onWindows:
		fix, show, step = "you add this folder to your user PATH", "  "+dir, "Add the folder above, then open a new terminal."
	}
	s.printf("\nWarning: %s. %s cannot start %s in this\nproject until %s:\n%s\n", reason, joinAgents(registered, ", ", " and "), program, fix, show)
	return step
}

func (s *session) printSteps(steps []string) {
	for i, step := range steps {
		s.printf("  %d. ", i+1)
		for j, line := range strings.Split(step, "\n") {
			if j > 0 {
				s.printf("\n")
			}
			s.printf("%s", line)
		}
		s.printf("\n")
	}
}

func (s *session) exampleRequest() string {
	switch {
	case s.jira.url != "":
		return "Show my open Jira issues."
	case s.confluence.url != "":
		return "List the Confluence spaces."
	}
	return "List the open pull requests in <repository>."
}

var oldVariables = []string{
	"JIRA_ACCESS_TOKEN", "JIRA_PASSWORD", "JIRA_USERNAME", "JIRA_BASE_URL", "JIRA_API_VERSION", "JIRA_CA_FILE", "JIRA_MAX_ATTACHMENT_BYTES",
	"CONFLUENCE_PASSWORD", "CONFLUENCE_USERNAME", "CONFLUENCE_BASE_URL", "CONFLUENCE_CA_FILE",
	"BITBUCKET_BEARER_TOKEN", "BITBUCKET_BASE_URL", "BITBUCKET_PROJECT_KEY", "BITBUCKET_USER_SLUG", "BITBUCKET_CA_FILE",
	"ATLASSIAN_TLS_VERIFY", "ATLASSIAN_LOG_LEVEL", "ATLASSIAN_CONNECT_TIMEOUT", "ATLASSIAN_REQUEST_TIMEOUT", "ATLASSIAN_MAX_RESPONSE_BYTES",
}

// printOldVariables explains how to remove the variables. Setup never removes them itself.
func (s *session) printOldVariables() {
	var found []string
	for _, name := range oldVariables {
		if s.getenv(name) != "" || s.userEnv(name) != "" {
			found = append(found, name)
		}
	}
	if len(found) == 0 {
		return
	}
	s.printf("\nYour old environment variables are still set. The registered agents do not need\nthem now. Keep them if another tool uses them. To remove them, ")
	if !onWindows {
		s.printf("delete their\n\"export\" lines from your shell profile (for example ~/.bashrc), then open a new\nterminal: %s\n", strings.Join(found, ", "))
		return
	}
	s.printf("run:\n")
	for _, name := range found {
		s.printf("  [Environment]::SetEnvironmentVariable('%s', $null, 'User')\n", name)
	}
}

// rerunCommand returns the command for later and whether it needs a new terminal.
func (s *session) rerunCommand() (command string, newTerminal bool) {
	here := s.commandHere()
	if here != byName {
		if _, mine := s.findByName(s.nextPath()); mine {
			return byName, true
		}
	}
	return here, false
}

func (s *session) hasUsualName() bool {
	return strings.TrimSuffix(filepath.Base(s.executable), ".exe") == "atlassian-mcp"
}

// commandHere returns a command that works as shown in the current terminal.
func (s *session) commandHere() string {
	if _, mine := s.findByName(s.getenv("PATH")); mine {
		return byName
	}
	if onWindows {
		if strings.ContainsAny(s.executable, "$`") {
			return "& '" + strings.ReplaceAll(s.executable, "'", "''") + "' setup"
		}
		return `& "` + s.executable + `" setup`
	}
	path := s.homeRelative(s.executable, "~")
	if strings.ContainsFunc(strings.TrimPrefix(path, "~"), func(r rune) bool {
		return !strings.ContainsRune("/._-+", r) && (r < '0' || r > '9') && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z')
	}) {
		path = "'" + strings.ReplaceAll(s.executable, "'", `'\''`) + "'"
	}
	return path + " setup"
}

// homeRelative shortens a path below the home folder for a Linux shell command.
func (s *session) homeRelative(path, home string) string {
	rest, below := strings.CutPrefix(path, s.home+string(filepath.Separator))
	if home == "$HOME" {
		// The result stands between double quotes.
		quote := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`")
		path, rest = quote.Replace(path), quote.Replace(rest)
	}
	if !below {
		return path
	}
	return home + "/" + rest
}

func (s *session) printStopped() {
	if s.hadFile {
		s.printf("Setup stopped. Your earlier settings were not changed.\n")
	} else {
		s.printf("Setup stopped. No settings were saved.\n")
	}
}

func (s *session) reportPartial(done, left []string) error {
	s.printf("\nSetup stopped before it was complete.\n  Done:      %s\n  Not done:  %s\nTo finish, run: %s\n",
		cmp.Or(strings.Join(done, ", "), none), cmp.Or(strings.Join(left, ", "), none), s.commandHere())
	return errPartial
}

// reportStore explains why nothing was saved.
func (s *session) reportStore(err error) error {
	if errors.Is(err, errSettingsChanged) {
		s.printf("Your settings file changed while setup was running:\n  %s\nSetup did not overwrite it. No new credentials were saved. Run setup again.\n", s.store.path())
		s.printLeftovers(err)
		return errReported
	}
	var private *unsafeError
	if !errors.As(err, &private) {
		s.printf("Setup cannot save your settings in this folder:\n  %s\n", filepath.Dir(s.store.path()))
		if s.untouched(err) {
			s.printf("No new credentials were saved.\n")
			if s.hadFile {
				s.printf("Your earlier settings were not changed.\n")
			}
		}
		s.printLeftovers(err)
		return errReported
	}
	s.printf("Setup cannot save your credentials safely. Other users may be able to read:\n  %s\n", private.path)
	if s.untouched(err) {
		s.printf("No new credentials were saved.\n")
	}
	what := "folder"
	if private.path == s.store.path() {
		what = "file"
	}
	switch private.reason {
	case otherOwner:
		s.printf("This %s belongs to another user.\n", what)
	case notPlain:
		s.printf("This is not a normal %s, for example a link.\n", what)
	}
	s.printLeftovers(err)
	switch {
	case s.hadFile:
		if s.untouched(err) {
			s.printf("Your earlier settings were not changed.\n")
		}
	case private.reason == openToOthers && !onWindows:
		s.printf("Run these commands, then run setup again:\n  chmod 700 ~/.atlassian-mcp\n")
		if _, err := os.Lstat(s.store.path()); err == nil {
			s.printf("  chmod 600 ~/.atlassian-mcp/credentials.json\n")
		}
	default:
		s.printf("Rename or delete this %s, then run setup again.\n", what)
	}
	return errReported
}

// untouched reports whether a failed save left the settings file as it was before. That is not
// proven if the file could not be checked or deleted, or the earlier settings not moved back.
func (s *session) untouched(err error) bool {
	var unverified *unverifiedError
	if errors.As(err, &unverified) {
		return false
	}
	for leftover := (*leftoverError)(nil); errors.As(err, &leftover); err = leftover.original {
		if leftover.earlier || leftover.path == s.store.path() {
			return false
		}
	}
	return true
}

func (s *session) printLeftovers(err error) {
	var unverified *unverifiedError
	if errors.As(err, &unverified) {
		s.printf("Setup could not check your settings file after the error. Check it before you run setup again:\n  %s\n", s.store.path())
	}
	for leftover := (*leftoverError)(nil); errors.As(err, &leftover); err = leftover.original {
		if leftover.earlier {
			s.printf("Your earlier settings are now in this file. Rename it to credentials.json:\n  %s\n", leftover.path)
		} else {
			s.printf("Setup could not delete this file. Delete it, because it contains credentials:\n  %s\n", leftover.path)
		}
	}
}
