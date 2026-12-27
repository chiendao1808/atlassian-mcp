package config

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
)

// The parser gives the same result as url.Parse of the trimmed address. Only the raw path may
// differ, and it changes the request only where url.Parse would lose a typed escape.
func TestParseBaseURL(t *testing.T) {
	const host = "https://wiki.example"
	// The request for these paths is the same as with url.Parse.
	unchanged := map[string]struct{ path, escaped, decoded string }{
		"no path":                           {"", "", ""},
		"one slash":                         {"/", "/", "/"},
		"two slashes":                       {"//", "//", "//"},
		"only an encoded slash":             {"/%2F", "/%2F", "//"},
		"two leading slashes":               {"//wiki", "//wiki", "//wiki"},
		"dot segments":                      {"/a/../b", "/a/../b", "/a/../b"},
		"brackets":                          {"/a[b]", "/a[b]", "/a[b]"},
		"brackets before an encoded slash":  {"/a[b]%2F", "/a[b]%2F", "/a[b]/"},
		"semicolon":                         {"/a;b", "/a;b", "/a;b"},
		"plus":                              {"/a+b", "/a+b", "/a+b"},
		"parentheses":                       {"/a(b)", "/a(b)", "/a(b)"},
		"encoded percent sign":              {"/a%25b", "/a%25b", "/a%b"},
		"encoded escape":                    {"/a%252Fb", "/a%252Fb", "/a%2Fb"},
		"escape in small letters":           {"/%c3%a9", "/%c3%a9", "/é"},
		"encoded slash":                     {"/a%2Fb", "/a%2Fb", "/a/b"},
		"encoded slash and ending slash":    {"/a%2Fb/", "/a%2Fb/", "/a/b/"},
		"raw space without an escape":       {"/my wiki", "/my%20wiki", "/my wiki"},
		"raw accent without an escape":      {"/é", "/%C3%A9", "/é"},
		"raw space before the ending slash": {"/wiki /", "/wiki%20/", "/wiki /"},
		"parentheses and space, no escapes": {"/a(b) c", "/a%28b%29%20c", "/a(b) c"},
		"query and fragment after the path": {"/my wiki?q=%2F#a%20b", "/my%20wiki", "/my wiki"},
	}
	// One raw character makes Go encode the whole decoded path again. The parser encodes only the
	// raw text and keeps each escape as typed.
	repaired := map[string]struct{ path, escaped, decoded string }{
		"space, encoded slash and ending slash": {"/my wiki%2F/", "/my%20wiki%2F/", "/my wiki//"},
		"space before an encoded slash":         {"/my wiki%2Fb", "/my%20wiki%2Fb", "/my wiki/b"},
		"accent before an encoded slash":        {"/é%2Fb", "/%C3%A9%2Fb", "/é/b"},
		"small escape":                          {"/a b%2fc", "/a%20b%2fc", "/a b/c"},
		"encoded percent sign":                  {"/a b%25", "/a%20b%25", "/a b%"},
		"encoded escape":                        {"/a b%252Fc", "/a%20b%252Fc", "/a b%2Fc"},
		"encoded semicolon":                     {"/a b%3Bc", "/a%20b%3Bc", "/a b;c"},
		"encoded plus":                          {"/a b%2Bc", "/a%20b%2Bc", "/a b+c"},
		"encoded letter":                        {"/a b%41", "/a%20b%41", "/a bA"},
		"encoded accent in small letters":       {"/a b%c3%a9", "/a%20b%c3%a9", "/a bé"},
		"adjacent escapes":                      {"/a b%2F%2f%41", "/a%20b%2F%2f%41", "/a b//A"},
		"raw pipe":                              {"/a|b%2F", "/a%7Cb%2F", "/a|b/"},
		"raw quote":                             {`/a"b%2F`, "/a%22b%2F", `/a"b/`},
		"raw backslash":                         {`/a\b%2F`, "/a%5Cb%2F", `/a\b/`},
		"brackets and space":                    {"/a[b] c%2Fd", "/a%5Bb%5D%20c%2Fd", "/a[b] c/d"},
		"a star after an escape":                {"/a b%2F*", "/a%20b%2F%2A", "/a b/*"},
		"dot segment is kept":                   {"/a/./b%2Fc d", "/a/./b%2Fc%20d", "/a/./b/c d"},
		"repeated slash is kept":                {"/a//b c%2Fd", "/a//b%20c%2Fd", "/a//b c/d"},
		"query and fragment after the path":     {"/é%2F?q=%2F#a%20b", "/%C3%A9%2F", "/é/"},
	}
	for group, cases := range map[string]map[string]struct{ path, escaped, decoded string }{
		"unchanged": unchanged, "repaired": repaired,
	} {
		for name, tc := range cases {
			t.Run(group+"/"+name, func(t *testing.T) {
				got, err := ParseBaseURL(host + tc.path)
				if err != nil {
					t.Fatal(err)
				}
				if got.EscapedPath() != tc.escaped || got.Path != tc.decoded {
					t.Errorf("path %q, escaped %q; want %q, %q", got.Path, got.EscapedPath(), tc.decoded, tc.escaped)
				}
				want, err := url.Parse(host + tc.path)
				if err != nil {
					t.Fatal(err)
				}
				if group == "unchanged" && want.EscapedPath() != tc.escaped {
					t.Errorf("url.Parse gives the path %q, so %q is a change", want.EscapedPath(), tc.escaped)
				}
				want.RawPath = got.RawPath
				if !reflect.DeepEqual(got, want) {
					t.Errorf("got %#v, want %#v", got, want)
				}
				// The clients get the address as text and parse it again.
				again, err := url.Parse(got.String())
				if err != nil || again.EscapedPath() != tc.escaped {
					t.Errorf("%q does not keep the escaped path %q: %v", got, tc.escaped, err)
				}
			})
		}
	}
}

// Whitespace around the whole address does not count. Whitespace inside it stays, and the spelling
// of the host and port stays as typed.
func TestParseBaseURL_Address(t *testing.T) {
	for name, tc := range map[string]struct{ raw, host, port, escaped string }{
		"space after the path":       {"https://wiki.example/wiki ", "wiki.example", "", "/wiki"},
		"whitespace on both sides":   {" \t\r\nhttps://wiki.example/wiki\u00a0\n", "wiki.example", "", "/wiki"},
		"space after the host":       {"https://wiki.example ", "wiki.example", "", ""},
		"space before a slash stays": {" https://wiki.example/wiki / ", "wiki.example", "", "/wiki%20/"},
		"address of IPv6":            {"https://[::1]:8443/my wiki%2F", "[::1]:8443", "8443", "/my%20wiki%2F"},
		"capitals and a padded port": {"HTTPS://HOST.Example:0443/é%2Fb ", "HOST.Example:0443", "0443", "/%C3%A9%2Fb"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := ParseBaseURL(tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			if got.Scheme != "https" || got.Host != tc.host || got.Port() != tc.port || got.EscapedPath() != tc.escaped {
				t.Errorf("scheme %q, host %q, port %q, path %q; want https, %q, %q, %q",
					got.Scheme, got.Host, got.Port(), got.EscapedPath(), tc.host, tc.port, tc.escaped)
			}
		})
	}
}

// An address that url.Parse refuses is refused with the same error.
func TestParseBaseURL_Errors(t *testing.T) {
	for _, raw := range []string{
		"https://wiki.example/a%zz",
		"https://wiki.example/a b%zz",
		"https://wiki.example/a%",
		"https://wiki.example/a b%2",
		"https://wiki.example/50% b",
		"https://wiki.example:port/wiki",
		"https://wiki .example/wiki",
		"https://wiki.example/a\tb",
		" https://wiki.example/a%zz ",
		"://wiki.example",
	} {
		_, want := url.Parse(strings.TrimSpace(raw))
		if want == nil {
			t.Fatalf("url.Parse accepts %q", raw)
		}
		got, err := ParseBaseURL(raw)
		if got != nil || !reflect.DeepEqual(err, want) {
			t.Errorf("ParseBaseURL(%q) = %v, %v; want the error %v", raw, got, err, want)
		}
	}
}

// Only literal slashes at the end of the path go away. An encoded slash is part of a name and stays.
func TestTrimPathSlashes(t *testing.T) {
	const host = "https://wiki.example"
	for name, tc := range map[string]struct{ path, escaped, decoded string }{
		"empty path":                      {"", "", ""},
		"one slash":                       {"/", "", ""},
		"two slashes":                     {"//", "", ""},
		"no slash at the end":             {"/wiki", "/wiki", "/wiki"},
		"one slash at the end":            {"/wiki/", "/wiki", "/wiki"},
		"two slashes at the end":          {"/wiki//", "/wiki", "/wiki"},
		"inner slashes stay":              {"//a//b/", "//a//b", "//a//b"},
		"encoded slash at the end":        {"/a%2F", "/a%2F", "/a/"},
		"slashes after an encoded slash":  {"/a%2F//", "/a%2F", "/a/"},
		"only an encoded slash":           {"/%2F", "/%2F", "//"},
		"repaired path":                   {"/my wiki%2F//", "/my%20wiki%2F", "/my wiki/"},
		"raw space before the slash":      {"/wiki /", "/wiki%20", "/wiki "},
		"raw accent before the slash":     {"/é/", "/%C3%A9", "/é"},
		"escape in small letters is kept": {"/a%2f/", "/a%2f", "/a/"},
	} {
		t.Run(name, func(t *testing.T) {
			u, err := ParseBaseURL(host + tc.path)
			if err != nil {
				t.Fatal(err)
			}
			TrimPathSlashes(u)
			if u.EscapedPath() != tc.escaped || u.Path != tc.decoded {
				t.Errorf("path %q, escaped %q; want %q, %q", u.Path, u.EscapedPath(), tc.decoded, tc.escaped)
			}
			// EscapedPath ignores a RawPath that does not match Path, so it is checked on its own.
			if u.RawPath != "" && u.RawPath != tc.escaped {
				t.Errorf("RawPath %q does not match the path %q", u.RawPath, tc.escaped)
			}
			if got := u.String(); got != host+tc.escaped {
				t.Errorf("address %q, want %q", got, host+tc.escaped)
			}
		})
	}
}

// Slashes in a query or fragment are not part of the path.
func TestTrimPathSlashes_KeepsQueryAndFragment(t *testing.T) {
	u, err := ParseBaseURL("https://wiki.example/wiki/?q=a/#b/")
	if err != nil {
		t.Fatal(err)
	}
	TrimPathSlashes(u)
	if got := u.String(); got != "https://wiki.example/wiki?q=a/#b/" {
		t.Errorf("address %q", got)
	}
}
