package readme

// What a reader relies on in README.md: the two one-command installers and the redirect rule.

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	downloadBase  = "https://github.com/chiendao1808/atlassian-mcp/releases/latest/download/"
	redirectClaim = "setup and the server block every redirect that changes the scheme, host or port"
)

var (
	listItem = regexp.MustCompile(`^([-*+]|\d+\.) `)
	// The claim must start a sentence, paragraph or list item, after an optional list marker
	// and bold one-word label, so that words in front of it cannot negate it.
	claimStart = regexp.MustCompile(`(^(([-*+]|\d+\.) )?(\*\*\w+:\*\* )?|[.!?] )` + regexp.QuoteMeta(redirectClaim))
)

// section returns the lines under the "## title" heading, up to the next heading of that level.
func section(readme, title string) []string {
	var lines []string
	inside, fenced := false, false
	for line := range strings.Lines(readme) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
		} else if !fenced && strings.HasPrefix(line, "## ") {
			inside = line == "## "+title
			continue
		}
		if inside {
			lines = append(lines, line)
		}
	}
	return lines
}

// fencedLines returns the lines that are inside fenced code blocks.
func fencedLines(lines []string) []string {
	var code []string
	fenced := false
	for _, line := range lines {
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
		} else if fenced {
			code = append(code, line)
		}
	}
	return code
}

// claimsRedirectsBlocked reports whether one paragraph or list item of the Security section
// makes the positive claim at the start of a sentence. Line wraps and letter case do not matter.
func claimsRedirectsBlocked(readme string) bool {
	var block []string
	for _, line := range append(section(readme, "Security"), "") {
		if line == "" || listItem.MatchString(line) {
			text := strings.ToLower(strings.Join(strings.Fields(strings.Join(block, " ")), " "))
			if claimStart.MatchString(text) {
				return true
			}
			block = block[:0]
		}
		block = append(block, line)
	}
	return false
}

func readReadme(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestInstallCommands(t *testing.T) {
	code := fencedLines(section(readReadme(t), "Install"))
	for _, install := range []struct{ script, command string }{
		{"install.ps1", "irm " + downloadBase + "install.ps1 | iex"},
		{"install.sh", "curl -fsSL " + downloadBase + "install.sh | bash"},
	} {
		if !slices.Contains(code, install.command) {
			t.Errorf("README.md: the Install section has no code block line %q", install.command)
		}
		if _, err := os.Stat("../../scripts/" + install.script); err != nil {
			t.Errorf("README.md downloads %s, but scripts/ does not provide it: %v", install.script, err)
		}
	}
}

func TestSecuritySaysRedirectsAreBlocked(t *testing.T) {
	if !claimsRedirectsBlocked(readReadme(t)) {
		t.Errorf("README.md: no sentence in the Security section starts with %q", redirectClaim)
	}
}

func TestRedirectClaimCheck(t *testing.T) {
	for _, sample := range []struct {
		name, text string
		want       bool
	}{
		{"wrapped CRLF list item", "- Setup and the Server BLOCK every redirect that\r\n  changes the scheme, host or\r\n  port.", true},
		{"bold label", "- **Redirects:** setup and the server block every redirect that changes the scheme, host or port, also from `http` to `https`.", true},
		{"second sentence", "- **Redirects:** read this first. Setup and the server block every redirect that changes the scheme, host or port.", true},
		{"negated from outside", "It is false that setup and the server block every redirect that changes the scheme, host or port.", false},
		{"negated after bold label", "- **Redirects:** it is not true that setup and the server block every redirect that changes the scheme, host or port.", false},
		{"negated verb", "Setup and the server do not block every redirect that changes the scheme, host or port.", false},
		{"negated passive", "Redirects that change the scheme, host or\nport are not blocked.", false},
		{"split over two list items", "- Setup and the server block every redirect\n- that changes the scheme, host or port.", false},
	} {
		t.Run(sample.name, func(t *testing.T) {
			if got := claimsRedirectsBlocked("## Security\r\n\r\n" + sample.text); got != sample.want {
				t.Errorf("claimsRedirectsBlocked(%q) = %v, want %v", sample.text, got, sample.want)
			}
		})
	}
}
