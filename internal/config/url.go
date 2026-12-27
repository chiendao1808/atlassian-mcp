package config

import (
	"net/url"
	"strings"
)

// ParseBaseURL parses the address of a server and ignores whitespace around it. It keeps every
// escape in the path as typed and encodes only the text between them. Requests and the comparison
// of addresses must both use it, so that a credential stays with the path that it was entered for.
func ParseBaseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, err
	}
	if u.RawPath == "" || u.RawPath == u.EscapedPath() {
		return u, nil
	}
	// One character that needs encoding makes net/url encode the whole decoded path again, which
	// turns a typed %2F into a slash.
	var escaped strings.Builder
	rest := u.RawPath
	for {
		text, after, found := strings.Cut(rest, "%")
		// The added slash avoids the special case of net/url for a path that is only "*".
		literal := url.URL{Path: "/" + text}
		escaped.WriteString(literal.EscapedPath()[1:])
		if !found {
			break
		}
		// Parse accepted the path, so two hex digits follow each percent sign.
		escaped.WriteString("%" + after[:2])
		rest = after[2:]
	}
	u.RawPath = escaped.String()
	return u, nil
}

// TrimPathSlashes removes the slashes at the end of the path of a URL from ParseBaseURL. An
// encoded slash is part of a name and stays, although Path shows it as a slash too.
func TrimPathSlashes(u *url.URL) {
	escaped := u.EscapedPath()
	trimmed := strings.TrimRight(escaped, "/")
	u.Path = u.Path[:len(u.Path)-(len(escaped)-len(trimmed))]
	u.RawPath = strings.TrimRight(u.RawPath, "/")
}
