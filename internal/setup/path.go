package setup

import (
	"cmp"
	"os"
	"path/filepath"
	"strings"

	"github.com/chiendao1808/atlassian-mcp/internal/setup/console"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/pathlist"
)

// askPath offers to change the stored PATH on Windows. On Linux setup never edits the profile.
func (s *session) askPath(withAgents bool) (bool, error) {
	if !onWindows {
		return false, nil
	}
	dir := filepath.Dir(s.executable)
	stored, err := s.userPath()
	if err != nil {
		s.Printf("Setup cannot read your user PATH and does not change it.\n")
		return false, nil
	}
	if pathlist.OnPath(stored, dir) {
		return false, nil
	}
	if strings.Contains(dir, ";") {
		s.Printf("Setup cannot add this folder to your user PATH, because its path contains a semicolon: %s\n", dir)
		return false, nil
	}
	reason := "This lets you run atlassian-mcp by name."
	if s.project != "" && withAgents {
		reason = "Agents in this project cannot start atlassian-mcp without it."
	}
	yes, err := s.Confirm(console.Text("Add %s to your user PATH?\n%s [Y/n]: ", dir, reason), true)
	if err == nil && !yes {
		s.Printf("PATH was not changed.\n")
	}
	return yes, err
}

// lookup says what the name atlassian-mcp starts.
type lookup int

const (
	findsNothing lookup = iota
	findsOther
	findsThis
	findsUnknown // a stored PATH could not be read
)

// findByName looks for the first atlassian-mcp on a PATH, as a terminal does.
func (s *session) findByName(list string) lookup {
	extensions := []string{""}
	if onWindows {
		extensions = strings.Split(cmp.Or(s.getenv("PATHEXT"), ".COM;.EXE;.BAT;.CMD"), ";")
	}
	for _, dir := range filepath.SplitList(list) {
		// Linux shells use each entry as written, and an empty one means the work folder.
		if onWindows {
			if dir = strings.TrimSpace(dir); dir == "" {
				continue
			}
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(s.workDir, dir)
		}
		for _, extension := range extensions {
			info, err := os.Stat(filepath.Join(dir, "atlassian-mcp"+extension))
			if err != nil || !info.Mode().IsRegular() || !onWindows && info.Mode().Perm()&0o111 == 0 {
				continue
			}
			if own, err := os.Stat(s.executable); err == nil && os.SameFile(info, own) {
				return findsThis
			}
			return findsOther
		}
	}
	return findsNothing
}

// findLater looks on the PATH of new terminals. Windows builds it from the stored values, so an
// entry of this terminal alone proves nothing. Linux stores none, so this terminal has to do.
func (s *session) findLater() lookup {
	if !onWindows {
		return s.findByName(s.getenv("PATH"))
	}
	machine, err := s.machinePath()
	if err != nil {
		return findsUnknown
	}
	user, err := s.userPath()
	if err != nil {
		return findsUnknown
	}
	return s.findByName(machine + ";" + user)
}
