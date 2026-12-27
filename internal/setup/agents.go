package setup

import (
	"cmp"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/chiendao1808/atlassian-mcp/internal/setup/console"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/registration"
)

// Step 3: agents.

func (s *session) stepAgents() error {
	if !s.bitbucketChosen {
		s.bitbucketUser = s.jira.account
	}
	s.Printf("\nStep 3 of 3: Agents\n")
	if len(s.detected) == 0 && !s.agentsChosen {
		s.Printf("No supported agent was found on this computer.\n")
		if err := s.askAgents(); err != nil {
			return err
		}
		s.Printf("\n")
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
			s.Printf("Not checked: %s. It may not work until you can reach it.\n", names[0])
		} else if len(names) > 1 {
			s.Printf("Not checked: %s. They may not work until you can reach them.\n", strings.Join(names, ", "))
		}
		n, err := s.Choose("Press Enter to save, or type a number to change one: ", len(rows), 0)
		if err != nil {
			return err
		}
		if n > 0 {
			if err := rows[n-1].edit(); err != nil {
				return err
			}
			s.Printf("\n")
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
	s.Printf("\n")
	var numbers []string
	for i, a := range registration.Agents {
		found := ""
		if slices.Contains(s.detected, a) {
			found = "found"
		}
		s.Printf("%s\n", strings.TrimRight(console.Text("%3d. %-11s  %s", i+1, a.String(), found), " "))
		if slices.Contains(s.selected, a) {
			numbers = append(numbers, strconv.Itoa(i+1))
		}
	}
	prompt, current := "Agents to set up, for example 2,3 (none = no agents): ", strings.Join(numbers, ",")
	if current == "" && s.agentsChosen {
		current = none
	}
	if current != "" {
		prompt = console.Text("Agents to set up, for example 2,3 (none = no agents) [%s]: ", current)
	}
	for {
		answer, err := s.Line(prompt)
		if err != nil {
			return err
		}
		if answer == "" && current != "" {
			return nil
		}
		selected, ok := parseAgents(answer)
		if !ok {
			s.Printf("Type numbers from 1 to %d or names, for example 2,3, or none.\n", len(registration.Agents))
			continue
		}
		before := s.selected
		s.selected, s.agentsChosen = selected, true
		for _, a := range before {
			if !slices.Contains(selected, a) && s.agents.HasEntry(a, s.project) {
				s.Printf("%s keeps its current entry. Setup does not remove entries.\n", a.String())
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
	s.Printf(`Use in:
  1. All your projects (user scope)
  2. One project only (project scope). Setup adds an entry to this project's
     agent files. The new Atlassian entry contains no URL, user name or token.
`)
	n, err := s.Choose(console.Text("Choose [%d]: ", current), 2, current)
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
		prompt = console.Text("Project folder [%s]: ", folder)
	}
	for {
		answer, err := s.Line(prompt)
		if err != nil {
			return err
		}
		path := folder
		if answer != "" {
			path = s.resolvePath(answer)
		}
		if path == "" {
			s.Printf("Type the path of a project folder.\n")
			continue
		}
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			s.Printf("Folder not found: %s\n", path)
			continue
		}
		if sameFolder(path, s.home) {
			// Its agent files are the user files, which need the full program path.
			s.Printf("This is your home folder. Type the path of a project folder.\n")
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
	s.Printf("The user name is the last part of your Bitbucket profile address: /users/<name>\nIt is used to approve pull requests.\n")
	prompt := "Bitbucket user (none = leave empty): "
	if s.bitbucketUser != "" {
		prompt = console.Text("Bitbucket user (none = leave empty) [%s]: ", s.bitbucketUser)
	}
	answer, err := s.Line(prompt)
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
		change, err := s.agents.Plan(s.Ctx, a, s.project)
		if s.Ctx.Err() != nil {
			return nil, console.ErrCanceled
		}
		var fileErr *registration.FileError
		if errors.As(err, &fileErr) {
			s.Printf("\n%s cannot be set up. %s:\n  %s\nSetup will not change it. Fix the file, then run setup again.\n",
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
		s.Printf("\n")
		return nil, nil
	}
	return changes, nil
}
