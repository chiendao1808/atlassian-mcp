package setup

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/chiendao1808/atlassian-mcp/internal/setup/console"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/registration"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/storage"
)

func (s *session) printRegistered(width int, c *registration.Change) {
	s.Printf("%-*s  registered", width, c.Agent.String())
	if s.project != "" {
		s.Printf(" in %s", c.Path)
	}
	if c.State == registration.Legacy || c.State == registration.Foreign {
		s.Printf(" (replaced the old entry)")
	}
	s.Printf("\n")
	if s.project == "" || c.State == registration.Current {
		return
	}
	s.Printf("Before you commit this file, check it for tokens from other tools.\n")
	if c.HadToken {
		s.Printf("Removed an old token from %s.\nIf that file was ever committed, revoke the token and create a new one.\n", c.Path)
	}
}

func (s *session) printClosing(registered []registration.Agent, failed []failure, pathFailed bool) {
	dir := filepath.Dir(s.executable)
	later := s.findLater()
	command, newTerminal := s.rerunCommand(later)
	// Agents in a project start the program by name, from the PATH of a new terminal.
	byAgents := s.project != "" && len(registered) > 0
	warnProject := byAgents && (later == findsNothing || later == findsOther)
	pathStep := ""
	switch {
	case warnProject:
		pathStep = s.warnProjectPath(registered, dir, later)
	case byAgents && later == findsUnknown:
		s.Printf("\nSetup cannot check the PATH of new terminals. %s can start atlassian-mcp in\nthis project only if this folder is on your PATH:\n  %s\n", joinAgents(registered, ", ", " and "), dir)
	case byAgents && !onWindows:
		// An agent that a desktop starts may not get the PATH of this terminal.
		names := joinAgents(registered, ", ", " and ")
		s.Printf("\nSetup cannot check the PATH that %s will get. If %s cannot start\natlassian-mcp in this project, add this line to your shell profile\n(for example ~/.bashrc), then open a new terminal:\n%s\n", names, names, s.exportLine(dir))
	case later != findsThis && !onWindows:
		s.Printf("\nTo run atlassian-mcp by name, add this line to your shell profile\n(for example ~/.bashrc), then open a new terminal:\n%s\n", s.exportLine(dir))
	}

	var steps []string
	if len(failed) > 0 || pathFailed {
		s.Printf("\nSetup is not complete. Your settings are saved.\n")
		if warnProject {
			steps = append(steps, pathStep)
		}
		for _, f := range failed {
			if f.change.Agent == registration.ClaudeCode && s.project == "" {
				steps = append(steps, "Check that this command works: claude --version")
			} else {
				steps = append(steps, console.Text("Check that you can change this file: %s", f.change.Path))
			}
		}
		again := "Run: "
		if strings.HasPrefix(command, "atlassian-mcp ") {
			again = "Open a new terminal and run: "
		}
		steps = append(steps, again+command+"\n     Press Enter to keep your saved values.")
		s.printSteps(steps)
		if warnProject {
			s.Printf("After step 1, close and reopen %s.\n", joinAgents(registered, ", ", " and "))
		} else if len(registered) == 1 {
			s.Printf("%s is ready after you close and reopen it.\n", registered[0].String())
		} else if len(registered) > 1 {
			s.Printf("%s are ready after you close and reopen them.\n", joinAgents(registered, ", ", " and "))
		}
	} else {
		if len(registered) == 0 {
			s.Printf("\nDone.\n")
		} else {
			s.Printf("\nDone. Next:\n")
			if warnProject {
				steps = append(steps, pathStep)
			}
			steps = append(steps, "Close and reopen "+joinAgents(registered, ", ", " and ")+".")
			if example := s.exampleRequest(); example != "" {
				steps = append(steps, `Ask your agent: "`+example+`"`)
			}
			s.printSteps(steps)
		}
		if s.project != "" && len(registered) > 0 {
			s.Printf("Teammates who use this project must also install atlassian-mcp.\n")
		}
		if newTerminal {
			s.Printf("To change settings later, open a new terminal and run: %s\n", command)
		} else {
			s.Printf("To change settings later, run: %s\n", command)
		}
	}
	for _, p := range s.products() {
		if p.lacksToken() {
			s.Printf("\n%s will not work without a token. Run setup again to add one.\nThen reopen your agents. The server reads settings only at startup.\n", p.name)
		} else if p.secret == "" {
			s.Printf("\n%s has no saved password. Ask your agent to sign in to %s, or\nrun setup again to save a password.\n", p.name, p.name)
		}
	}
	s.printOldVariables()
}

func (s *session) exportLine(dir string) string {
	return "  export PATH=\"" + s.homeRelative(dir, "$HOME") + ":$PATH\""
}

// warnProjectPath explains why agents in the project cannot start this program by its name. It
// returns the step that solves this.
func (s *session) warnProjectPath(registered []registration.Agent, dir string, later lookup) (step string) {
	reason, program := "atlassian-mcp is not on your PATH", "it"
	other := later == findsOther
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
	s.Printf("\nWarning: %s. %s cannot start %s in this\nproject until %s:\n%s\n", reason, joinAgents(registered, ", ", " and "), program, fix, show)
	return step
}

func (s *session) printSteps(steps []string) {
	for i, step := range steps {
		s.Printf("  %d. ", i+1)
		for j, line := range strings.Split(step, "\n") {
			if j > 0 {
				s.Printf("\n")
			}
			s.Printf("%s", line)
		}
		s.Printf("\n")
	}
}

// exampleRequest returns a request that the saved settings can answer, or "" if there is none.
func (s *session) exampleRequest() string {
	switch {
	case s.jira.url != "" && !s.jira.lacksToken():
		return "Show my open Jira issues."
	case s.confluence.url != "":
		return "List the Confluence spaces."
	case s.bitbucket.url != "" && !s.bitbucket.lacksToken():
		return "List the open pull requests in <repository>."
	}
	return ""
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
	s.Printf("\nYour old environment variables are still set. The registered agents do not need\nthem now. Keep them if another tool uses them. To remove them, ")
	if !onWindows {
		s.Printf("delete their\n\"export\" lines from your shell profile (for example ~/.bashrc), then open a new\nterminal: %s\n", strings.Join(found, ", "))
		return
	}
	s.Printf("run:\n")
	for _, name := range found {
		s.Printf("  [Environment]::SetEnvironmentVariable('%s', $null, 'User')\n", name)
	}
}

// rerunCommand returns the command for later and whether it needs a new terminal.
func (s *session) rerunCommand(later lookup) (command string, newTerminal bool) {
	if later != findsThis {
		return s.fullCommand(), false
	}
	return byName, s.findByName(s.getenv("PATH")) != findsThis
}

// commandHere returns a command that works as shown in the current terminal.
func (s *session) commandHere() string {
	if s.findByName(s.getenv("PATH")) == findsThis {
		return byName
	}
	return s.fullCommand()
}

// fullCommand starts this program by its path, whatever the PATH holds.
func (s *session) fullCommand() string {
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
		s.Printf("Setup stopped. Your earlier settings were not changed.\n")
	} else {
		s.Printf("Setup stopped. No settings were saved.\n")
	}
}

func (s *session) reportPartial(done, left []string) error {
	s.Printf("\nSetup stopped before it was complete.\n  Done:      %s\n  Not done:  %s\nTo finish, run: %s\n",
		cmp.Or(strings.Join(done, ", "), none), cmp.Or(strings.Join(left, ", "), none), s.commandHere())
	return errPartial
}

// reportStore explains why nothing was saved.
func (s *session) reportStore(err error) error {
	if errors.Is(err, storage.ErrSettingsChanged) {
		claim := ""
		if s.nothingSaved(err) {
			claim = "No new credentials were saved. "
		}
		s.Printf("Your settings file changed while setup was running:\n  %s\nSetup did not overwrite it. %sRun setup again.\n", s.store.Path(), claim)
		s.printLeftovers(err)
		return errReported
	}
	var private *storage.UnsafeError
	if !errors.As(err, &private) {
		s.Printf("Setup cannot save your settings in this folder:\n  %s\n", filepath.Dir(s.store.Path()))
		if s.nothingSaved(err) {
			s.Printf("No new credentials were saved.\n")
		}
		if s.hadFile && s.untouched(err) {
			s.Printf("Your earlier settings were not changed.\n")
		}
		s.printLeftovers(err)
		return errReported
	}
	s.Printf("Setup cannot save your credentials safely. Other users may be able to read:\n  %s\n", private.Path)
	if s.nothingSaved(err) {
		s.Printf("No new credentials were saved.\n")
	}
	what := "folder"
	if private.Path == s.store.Path() {
		what = "file"
	}
	switch private.Reason {
	case storage.OtherOwner:
		s.Printf("This %s belongs to another user.\n", what)
	case storage.NotPlain:
		s.Printf("This is not a normal %s, for example a link.\n", what)
	}
	s.printLeftovers(err)
	switch {
	case s.hadFile:
		if s.untouched(err) {
			s.Printf("Your earlier settings were not changed.\n")
		}
	case private.Reason == storage.OpenToOthers && !onWindows:
		s.Printf("Run these commands, then run setup again:\n  chmod 700 ~/.atlassian-mcp\n")
		if _, err := os.Lstat(s.store.Path()); err == nil {
			s.Printf("  chmod 600 ~/.atlassian-mcp/credentials.json\n")
		}
	default:
		s.Printf("Rename or delete this %s, then run setup again.\n", what)
	}
	return errReported
}

// untouched reports whether a failed save left the settings file as it was before. That is not
// proven if the file could not be checked or deleted, or the earlier settings not moved back.
func (s *session) untouched(err error) bool {
	var unverified *storage.UnverifiedError
	if errors.As(err, &unverified) {
		return false
	}
	for leftover := (*storage.LeftoverError)(nil); errors.As(err, &leftover); err = leftover.Unwrap() {
		if leftover.Earlier || leftover.Path == s.store.Path() {
			return false
		}
	}
	return true
}

// nothingSaved reports whether a failed save left no new credentials on the disk. Any file left
// behind may hold them, also one beside an untouched settings file.
func (s *session) nothingSaved(err error) bool {
	var leftover *storage.LeftoverError
	return s.untouched(err) && !errors.As(err, &leftover)
}

func (s *session) printLeftovers(err error) {
	var unverified *storage.UnverifiedError
	if errors.As(err, &unverified) {
		s.Printf("Setup could not check your settings file after the error. Check it before you run setup again:\n  %s\n", s.store.Path())
	}
	for leftover := (*storage.LeftoverError)(nil); errors.As(err, &leftover); err = leftover.Unwrap() {
		if leftover.Earlier {
			s.Printf("Your earlier settings are now in this file. Rename it to credentials.json:\n  %s\n", leftover.Path)
		} else {
			s.Printf("Setup could not delete this file. Delete it, because it contains credentials:\n  %s\n", leftover.Path)
		}
	}
}
