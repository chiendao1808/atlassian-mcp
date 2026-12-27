package setup

import (
	"cmp"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/chiendao1808/atlassian-mcp/internal/config"
	"github.com/chiendao1808/atlassian-mcp/internal/transport"
)

type outcome int

const (
	verified    outcome = iota
	rejected            // the server refused the credential
	unreachable         // no answer
	unexpected          // an answer that is not from this product
	redirected          // a redirect to another server, which was not followed
	untrusted           // the server certificate did not pass verification
)

type probeResult struct {
	outcome outcome
	status  int
	user    string // as the server spells it; never set for Bitbucket
	target  transport.RedirectError
}

// probe signs in with read-only requests. It uses the guarded client directly, because the module
// clients hide the redirect target that the user must see.
func probe(ctx context.Context, shared config.Shared, p *product) probeResult {
	client, err := transport.NewHTTPClient(shared, p.caFile)
	if err != nil {
		return probeResult{outcome: untrusted} // the CA file became unreadable
	}
	defer client.CloseIdleConnections()
	get := func(path string, out any) probeResult {
		return getJSON(ctx, client, shared.MaxResponseBytes, p, path, out)
	}

	switch p.name {
	case bitbucketName:
		// The API has no request for the own user, so this proves the token but not the user name.
		var page struct {
			Values *[]json.RawMessage `json:"values"`
		}
		result := get("/rest/api/1.0/dashboard/pull-requests?limit=1", &page)
		if result.outcome == verified && page.Values == nil {
			result.outcome = unexpected
		}
		return result
	case confluenceName:
		var user struct{ Type, Username string }
		result := get("/rest/api/user/current", &user)
		if result.outcome != verified {
			return result
		}
		switch user.Type {
		case "known":
			return p.signedInAs(result, cmp.Or(user.Username, p.username))
		case "anonymous":
			result.outcome, result.status = rejected, 0
		default:
			result.outcome = unexpected
		}
		return result
	}
	if !p.usesToken() {
		var server map[string]any
		if result := get("/rest/api/2/serverInfo", &server); result.outcome != verified {
			return result
		}
	}
	var user struct{ Name string }
	result := get("/rest/api/2/myself", &user)
	if result.outcome != verified {
		return result
	}
	if user.Name == "" {
		result.outcome = unexpected
		return result
	}
	return p.signedInAs(result, user.Name)
}

// signedInAs refuses a user name that gives back the credential. Setup would show and save that
// name, and send it to other servers. A short password may be part of the name that the user typed.
func (p *product) signedInAs(result probeResult, name string) probeResult {
	typed := !p.usesToken() && strings.EqualFold(name, p.username)
	if whole, _ := p.echo(name); whole && !typed {
		result.outcome = unexpected
		return result
	}
	result.user = name
	return result
}

// echo compares text from the server with the credential that the server got. It reports whether
// the text contains all of it, and whether the text is a part of it.
func (p *product) echo(text string) (whole, part bool) {
	// Both steps are needed: some letters are equal only as capitals.
	fold := func(s string) string { return strings.ToLower(strings.ToUpper(s)) }
	sent := []string{p.secret}
	if !p.usesToken() {
		pair := []byte(p.username + ":" + p.secret)
		sent = append(sent, base64.StdEncoding.EncodeToString(pair), base64.RawStdEncoding.EncodeToString(pair))
	}
	texts := []string{fold(text)}
	if decoded, err := url.PathUnescape(text); err == nil {
		texts = append(texts, fold(decoded))
	}
	for _, credential := range sent {
		credential = fold(credential)
		for _, text := range texts {
			whole = whole || credential != "" && strings.Contains(text, credential)
			part = part || text != "" && strings.Contains(credential, text)
		}
	}
	return whole, part
}

func getJSON(ctx context.Context, client *http.Client, limit int64, p *product, path string, out any) probeResult {
	base, err := config.ParseBaseURL(p.url)
	if err != nil {
		return probeResult{outcome: unreachable}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base.String(), "/")+path, nil)
	if err != nil {
		return probeResult{outcome: unreachable}
	}
	req.Header.Set("Accept", "application/json")
	if p.usesToken() {
		req.Header.Set("Authorization", "Bearer "+p.secret)
	} else {
		req.SetBasicAuth(p.username, p.secret)
	}
	res, err := client.Do(req)
	if err != nil {
		var redirect *transport.RedirectError
		var certificate *tls.CertificateVerificationError
		switch {
		case errors.As(err, &redirect):
			return probeResult{outcome: redirected, target: *redirect}
		case errors.As(err, &certificate):
			return probeResult{outcome: untrusted}
		case res != nil: // too many redirects
			return probeResult{outcome: unexpected, status: res.StatusCode}
		}
		return probeResult{outcome: unreachable}
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return probeResult{outcome: rejected, status: res.StatusCode}
	default:
		return probeResult{outcome: unexpected, status: res.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return probeResult{outcome: unreachable}
	}
	if int64(len(body)) > limit || json.Unmarshal(body, out) != nil {
		return probeResult{outcome: unexpected, status: res.StatusCode}
	}
	return probeResult{outcome: verified, status: res.StatusCode}
}

// originOf returns the parts of an address that S09 may show. It normalizes them like the redirect
// guard in the transport.
func originOf(raw string) transport.RedirectError {
	u, err := config.ParseBaseURL(raw)
	if err != nil {
		return transport.RedirectError{}
	}
	origin := transport.RedirectError{Scheme: strings.ToLower(u.Scheme), Host: strings.ToLower(u.Hostname()), Port: u.Port()}
	if port, err := strconv.Atoi(origin.Port); err == nil {
		origin.Port = strconv.Itoa(port)
	} else if origin.Port == "" {
		origin.Port = defaultPort(origin.Scheme)
	}
	return origin
}

func defaultPort(scheme string) string {
	switch scheme {
	case "https":
		return "443"
	case "http":
		return "80"
	}
	return ""
}

// hideEcho replaces each part of a redirect target that gives back the credential with "?".
func (p *product) hideEcho(target transport.RedirectError) transport.RedirectError {
	shown := target
	if whole, _ := p.echo(target.Scheme); whole && target.Scheme != "http" && target.Scheme != "https" {
		shown.Scheme = "?"
	}
	// A slash in the credential ends the host early, so a part of the credential counts too.
	if whole, part := p.echo(target.Host); (whole || part) && target.Host != originOf(p.url).Host {
		shown.Host = "?"
	}
	if whole, _ := p.echo(target.Port); whole && target.Port != defaultPort(target.Scheme) {
		shown.Port = "?"
	}
	return shown
}

// showOrigin prints an origin that a server may have chosen. Other than plain ASCII host
// characters become "?", because a similar letter could imitate a known name.
func showOrigin(o transport.RedirectError) string {
	plain := func(s, extra string) string {
		return strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune(extra, r) {
				return r
			}
			return '?'
		}, s)
	}
	host := plain(o.Host, ".-_:")
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	shown := plain(o.Scheme, "+.-") + "://" + host
	if o.Port != defaultPort(o.Scheme) {
		shown += ":" + plain(o.Port, "")
	}
	return shown
}

// sameServer compares addresses the way credentials are bound to them. Whitespace around the
// address, slashes at the end and the spelling of the scheme, host and port do not count. Other
// spellings match only if they give the same escaped request path: a raw space equals %20 and é
// equals %C3%A9, but A and %41 differ. An encoded slash is not a slash: it leads to another path,
// which must not get the credential.
func sameServer(a, b string) bool {
	path := func(raw string) string {
		u, err := config.ParseBaseURL(raw)
		if err != nil {
			return raw
		}
		return strings.TrimRight(u.EscapedPath(), "/")
	}
	return originOf(a) == originOf(b) && path(a) == path(b)
}
