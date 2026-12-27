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

// findByName looks for the first atlassian-mcp on a PATH, as a terminal does, and reports whether
// that is this program.
func (s *session) findByName(list string) (found, mine bool) {
	extensions := []string{""}
	if onWindows {
		extensions = strings.Split(cmp.Or(s.getenv("PATHEXT"), ".COM;.EXE;.BAT;.CMD"), ";")
	}
	for _, dir := range filepath.SplitList(list) {
		if s.hasUsualName() && pathlist.SamePathEntry(dir, filepath.Dir(s.executable)) {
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
