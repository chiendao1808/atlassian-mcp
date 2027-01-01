package setup

import (
	"cmp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/chiendao1808/atlassian-mcp/internal/config"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/console"
	"github.com/chiendao1808/atlassian-mcp/internal/transport"
)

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
	s.Printf("\nStep 2 of 3: Sign in\n")
	separate := asks && !s.warned
	if asks {
		s.warnPlainText()
	}
	for i, p := range open {
		if separate || asks && i > 0 {
			s.Printf("\n")
		}
		s.Printf("%s (%s)\n", p.name, p.url)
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
	s.Printf(`Warning: Credentials are saved as plain text. Any program you run can read them.
File: %s
What you type or paste shows as *.`, s.store.Path())
	if onWindows {
		s.Printf(" Right-click to paste.")
	}
	s.Printf("\n")
}

// firstCredential reports whether there is a credential to check.
func (s *session) firstCredential(p *product) (bool, error) {
	if p.secret != "" && !p.replace {
		if p.stored {
			s.Printf("  Using the saved %s.\n", p.secretName())
		} else {
			s.Printf("  Using the %s that you entered.\n", p.secretName())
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
		s.Printf("  Found %s in your environment for this URL.\n", found)
		yes, err := s.Confirm("  Use it? [Y/n]: ", true)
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
		s.Printf("  Get a token in Jira: your avatar > Profile > Personal access tokens.\n")
		return
	}
	s.Printf("  Get a token in Bitbucket: your avatar > Manage account > Personal Access Token.\n" +
		"  To work on pull requests, the token needs Repository write.\n")
}

func (s *session) askToken(p *product) (bool, error) {
	s.warnPlainText()
	s.printTokenHelp(p)
	prompt := "  Token: "
	if p.replace {
		prompt = console.Text("  New %s token (press Enter to keep the saved one): ", p.name)
	} else {
		s.Printf("  Press Enter to leave it out. Run setup again to add a token.\n")
	}
	secret, err := s.Secret(prompt)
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
	s.skip(p)
	return false, nil
}

func (s *session) askUsername(p *product) (bool, error) {
	s.warnPlainText()
	suggestion := p.username
	if suggestion == "" && p == s.confluence {
		suggestion = s.jira.account
	}
	prompt := "  User name (press Enter to sign in later): "
	if suggestion != "" {
		prompt = console.Text("  User name (none = sign in later) [%s]: ", suggestion)
	}
	answer, err := s.Line(prompt)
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
		prompt = console.Text("  New %s password (press Enter to keep the saved one): ", p.name)
	} else {
		s.Printf("  Press Enter to leave it out. You then give it to your agent when you sign in.\n")
	}
	secret, err := s.Secret(prompt)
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
	s.Printf("  Warning: Your password is saved in the same plain text file.\n")
}

func (s *session) skip(p *product) {
	p.setSecret("")
	p.state = skipped
	// After a rejected replacement, bind must not bring back the saved token that it replaced. The
	// saved token of another address or version stays available for a return to it.
	if p.usesToken() && p.saved != nil && p.saved.version == p.version && sameServer(p.saved.url, p.url) {
		p.saved = nil
	}
	s.Printf("  Not checked. No %s is saved.\n", p.secretName())
}

// retrySecret asks for a rejected secret again. Enter opens the other options.
func (s *session) retrySecret(p *product) (bool, error) {
	s.warnPlainText()
	prompt := "  Token (press Enter for other options): "
	if !p.usesToken() {
		if !p.warned {
			s.warnPassword(p)
		}
		prompt = console.Text("  Password for %s (press Enter for other options): ", p.username)
	} else if p == s.bitbucket {
		s.printTokenHelp(p)
	}
	secret, err := s.Secret(prompt)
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
		s.Printf("\n  1. Enter the token again\n  2. Change settings\n  3. Continue without a token\n  4. Stop without saving\n")
		n, err := s.Choose("  Choose [1]: ", 4, 1)
		switch {
		case err != nil:
			return false, err
		case n == 2:
			return false, errBack
		case n == 3:
			s.skip(p)
			return false, nil
		case n == 4:
			return false, console.ErrCanceled
		}
		return s.retrySecret(p)
	}
	s.Printf("\n  1. Enter the password again\n  2. Change the user name\n  3. Continue without a saved password\n" +
		"  4. Change settings\n  5. Stop without saving\n")
	n, err := s.Choose("  Choose [1]: ", 5, 1)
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
		return false, console.ErrCanceled
	}
	return s.retrySecret(p)
}

// check signs in once and handles the answer. It reports whether to check again.
func (s *session) check(p *product) (bool, error) {
	shared, _, err := config.LoadShared(s.file().Lookup)
	if err != nil {
		return false, err
	}
	s.Printf("  Checking ... ")
	p.account = "" // the name of an earlier check must not outlive a check that fails
	result := probe(s.Ctx, shared, p)
	if err := s.Discard(); err != nil {
		s.Printf("\n")
		return false, err
	}
	switch result.outcome {
	case verified:
		p.state = signedIn
		if p == s.bitbucket {
			s.Printf("Connected.\n")
			return false, nil
		}
		p.account = result.user
		s.Printf("Signed in as %s.\n", result.user)
		return false, nil
	case rejected:
		return s.handleRejected(p, result.status)
	case redirected:
		return s.handleRedirect(p, result.target)
	case untrusted:
		return s.handleUntrusted(p)
	case unreachable:
		s.Printf("Could not reach %s.\n  Is your VPN on?\n", p.url)
	default:
		s.Printf("%s gave an unexpected answer (%d).\n  Use the base address only, without a page path.\n", p.name, result.status)
	}
	s.Printf("  1. Try again\n  2. Continue without checking\n  3. Change settings\n")
	n, err := s.Choose("  Choose [1]: ", 3, 1)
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
		s.Printf("Rejected%s. The token may be wrong, expired or revoked.\n", code)
	} else {
		s.Printf("Rejected%s. The user name or password is wrong.\n", code)
	}
	if p.stored {
		p.saved = nil
	}
	p.setSecret("")
	p.noOffer = true
	if p == s.jira && !p.usesToken() {
		s.jiraRejections++
		if s.jiraRejections >= 2 {
			s.Printf("  Jira may block sign-in after several failed tries.\n" +
				"  Sign in to Jira in your browser first, then try again here.\n")
		}
	}
	return s.retrySecret(p)
}

// handleRedirect never offers the target as an answer: it may be a login page or a hostile server.
func (s *session) handleRedirect(p *product, target transport.RedirectError) (bool, error) {
	s.Printf(`Stopped. This address redirects to a different one:
    from  %s
    to    %s
  Your %s was not sent to the second address.
  Enter the final base address of %s. Ask your team if you are not sure.
`, showOrigin(originOf(p.url)), showOrigin(p.hideEcho(target)), p.secretName(), p.name)
	answer, err := s.askURL(console.Text("  %s URL (none = do not use %s): ", p.name, p.name), "")
	if err != nil {
		return false, err
	}
	name := p.secretName()
	if p.bind(addressOf(answer), p.version) {
		s.Printf("  The URL changed. You will enter the %s again.\n", name)
	}
	return false, errBack
}

func (s *session) handleUntrusted(p *product) (bool, error) {
	s.Printf("The server certificate is not trusted.\n")
	for {
		s.Printf("  1. Enter a CA file (your IT team can give you this file)\n  2. Try again\n"+
			"  3. Continue without checking. %s will not work until this is fixed.\n  4. Change settings\n", p.name)
		n, err := s.Choose("  Choose [1]: ", 4, 1)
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
			answer, err := s.Line(console.Text("  CA file for %s: ", p.name))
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
			s.Printf("  Cannot read a certificate from this file.\n")
		}
	}
}
