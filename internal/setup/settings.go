package setup

import (
	"cmp"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chiendao1808/atlassian-mcp/internal/config"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/console"
	"github.com/chiendao1808/atlassian-mcp/internal/transport"
)

// Step 1: settings.

type row struct {
	label, value string
	edit         func() error
}

func (s *session) printRows(width int, rows []row) {
	for i, r := range rows {
		s.Printf("%s\n", strings.TrimRight(console.Text("%3d. %-*s  %s", i+1, width, r.label, r.value), " "))
	}
}

func (s *session) stepSettings() error {
	title, prompt := "Step 1 of 3: Settings", "Press Enter if they are correct, or type a number to change one: "
	if s.loaded {
		title, prompt = "Step 1 of 3: Settings (saved)", "Press Enter to keep all values, or type a number to change one: "
	}
	if s.started {
		s.Printf("\n")
	}
	s.Printf("%s\n", title)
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
		s.Printf("\n")
		s.printRows(21, rows)
		if !s.tlsVerify {
			s.Printf("Warning: TLS verification is off. Credentials could be stolen on the network.\n")
		}
		for _, p := range s.products() {
			if originOf(p.url).Scheme == "http" {
				s.Printf("Warning: The %s URL uses http. Your credentials are sent without encryption.\n", p.name)
			}
		}
		s.Printf("Your credentials will be sent to these URLs. Check them now.\n")
		n, err := s.Choose(prompt, len(rows), 0)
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
	yes, err := s.Confirm("Turn off TLS verification? Credentials could be stolen on the network. [y/N]: ", false)
	if yes {
		s.setTLS(false)
	}
	return err
}

func (s *session) askTemplate() error {
	for {
		answer, err := s.Line("Team template file (press Enter if you do not have one): ")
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
			s.Printf("File not found: %s\n", path)
		case errors.As(err, &pathErr):
			s.Printf("Cannot use this file: it cannot be read.\n")
		default:
			s.Printf("Cannot use this file: %s.\n", err.Error())
			if errors.Is(err, config.ErrTemplateSecret) {
				s.Printf("A team template must not contain tokens or passwords. Tell the person who sent it.\n")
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
		s.Printf("Type the address of each product. Press Enter to skip a product.\n")
	}
	for len(s.products()) == 0 {
		for _, p := range []*product{s.jira, s.confluence, s.bitbucket} {
			address, err := s.askURL(console.Text("%s URL: ", p.name), none)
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
			s.Printf("Enter at least one URL.\n")
		}
	}
	for _, p := range s.products() {
		if urlProblem(p.url) != "" {
			// Do not show the saved value: it may contain a password.
			s.Printf("The saved %s URL is not valid.\n", p.name)
			address, err := s.askURL(console.Text("%s URL (none = do not use %s): ", p.name, p.name), "")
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
		s.Printf("The CA file for %s cannot be used: %s\n", p.name, p.caFile)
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
		answer, err := s.Line(prompt)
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
		s.Printf("The URL %s.\n", problem)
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
		s.Printf("%s%s %s is for the old %s. You will enter a new one in step 2.\n", owner, p.name, name, what)
	}
}

func (s *session) editURL(p *product) error {
	prompt := console.Text("%s URL (none = do not use %s): ", p.name, p.name)
	if p.url != "" {
		prompt = console.Text("%s URL (none = do not use %s) [%s]: ", p.name, p.name, p.url)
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
		answer, err := s.Line(console.Text("Jira version (10.7 = token, legacy = user name and password) [%s]: ", current))
		if err != nil {
			return err
		}
		switch version := strings.ToLower(cmp.Or(answer, current)); version {
		case tokenVersion, legacyVersion:
			s.rebind(p, p.url, version)
			return nil
		}
		s.Printf("Type 10.7 or legacy, or press Enter.\n")
	}
}

func (s *session) askKey(p *product) error {
	prompt := "Bitbucket project key: "
	if p.key != "" {
		prompt = console.Text("Bitbucket project key [%s]: ", p.key)
	}
	for {
		answer, err := s.Line(prompt)
		if err != nil {
			return err
		}
		if answer != "" {
			p.key = answer
		}
		if strings.TrimSpace(p.key) != "" {
			return nil
		}
		s.Printf("Type the project key, for example APP.\n")
	}
}

func (s *session) editUsername(p *product) error {
	answer, err := s.Line(console.Text("%s user name (none = sign in later) [%s]: ", p.name, p.username))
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
		s.Printf("%s password:\n  1. Keep the saved password\n  2. Enter a new password\n  3. Remove the saved password\n", p.name)
		n, err := s.Choose("Choose [1]: ", 3, 1)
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
	s.Printf("You will enter the new %s %s in step 2.\n", p.name, p.secretName())
	return nil
}

func (s *session) editCAFile(p *product) error {
	for {
		answer, err := s.Line(console.Text("%s CA file (none = system default) [%s]: ", p.name, cmp.Or(p.caFile, "system default")))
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
		s.Printf("Cannot read a certificate from this file.\n")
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
