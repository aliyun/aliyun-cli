package updatecheck

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// errorURLPattern matches absolute URLs embedded in transport error messages,
// for example `Get "https://token@host/path?Signature=...": dial tcp`.
var errorURLPattern = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.\-]*://[^\s"'<>]+`)

// quotedURLPattern matches a URL rendered inside double quotes, which is how
// url.Error and parse errors print it. A password may contain a space that is
// not a token boundary inside those quotes; errorURLPattern alone would stop
// before the '@' and leave the password suffix in the text.
var quotedURLPattern = regexp.MustCompile(`"([a-zA-Z][a-zA-Z0-9+.\-]*://[^"]*)"`)

// redactedURL replaces a URL whose host cannot be determined safely.
const redactedURL = "<redacted-url>"

// redactErrorText keeps only the scheme, host and path of every URL in an
// error message. Extension errors are cached under update-notifier-cache and
// printed by `aliyun upgrade --check`, while http.Client only masks the
// password part of a URL: a token used as the user name or a signed query
// string would otherwise be persisted. Only the reported text changes; the
// requests themselves are never rewritten.
// RedactErrorText exposes the same reduction for command output that renders
// error text outside this package (for example the batch extension update
// summary), so credentials or query tokens in a failed download URL are never
// printed.
func RedactErrorText(msg string) string {
	return redactErrorText(msg)
}

func redactErrorText(msg string) string {
	failedClosed := false
	redact := func(raw string) string {
		reduced, ok := redactURL(raw)
		if !ok {
			failedClosed = true
			return redactedURL
		}
		return reduced
	}
	msg = quotedURLPattern.ReplaceAllStringFunc(msg, func(m string) string {
		return `"` + redact(m[1:len(m)-1]) + `"`
	})
	msg = errorURLPattern.ReplaceAllStringFunc(msg, redact)
	if failedClosed {
		// net/url echoes the unparsable URL in its own detail
		// (`parse "…": invalid port ":secret" after host`), so text around the
		// replaced token may still carry a fragment of the credential.
		return redactedURL
	}
	return msg
}

// redactURL strips the fragment, the query string and any userinfo from a
// URL-looking token. It rewrites the raw text instead of round-tripping through
// net/url so that a password containing an unescaped delimiter still loses the
// userinfo. It reports false when the text cannot be reduced safely: a URL that
// net/url cannot parse may be echoed verbatim by the parser error, and a token
// cut before the '@' may hold truncated userinfo.
func redactURL(raw string) (string, bool) {
	sep := strings.Index(raw, "://")
	if sep < 0 {
		return raw, true
	}
	if _, err := url.Parse(raw); err != nil {
		return "", false
	}
	scheme, rest := raw[:sep+3], raw[sep+3:]

	// Userinfo may itself contain '/', '?', '#' or '@', so the authority starts
	// after the last '@' and those delimiters are only looked for beyond it.
	if at := strings.LastIndexByte(rest, '@'); at >= 0 {
		rest = rest[at+1:]
	} else if !plainAuthority(rest) {
		return "", false
	}

	authorityEnd := len(rest)
	for i := 0; i < len(rest); i++ {
		if rest[i] == '/' || rest[i] == '?' || rest[i] == '#' {
			authorityEnd = i
			break
		}
	}
	authority, tail := rest[:authorityEnd], rest[authorityEnd:]
	if i := strings.IndexByte(tail, '#'); i >= 0 {
		tail = tail[:i]
	}
	if i := strings.IndexByte(tail, '?'); i >= 0 {
		tail = tail[:i]
	}
	return scheme + authority + tail, true
}

// plainAuthority reports whether the text before the first delimiter can only
// be a host with an optional numeric port. A colon introducing anything else
// may be userinfo cut at a password space (`user:pa ss@host`), so the token is
// not printed as an authority.
func plainAuthority(rest string) bool {
	end := len(rest)
	for i := 0; i < len(rest); i++ {
		if rest[i] == '/' || rest[i] == '?' || rest[i] == '#' {
			end = i
			break
		}
	}
	authority := rest[:end]
	if authority == "" {
		// No authority at all: the text after the scheme is a path and cannot
		// hold userinfo.
		return true
	}
	if strings.HasPrefix(authority, "[") {
		closing := strings.IndexByte(authority, ']')
		if closing < 0 {
			return false
		}
		port := authority[closing+1:]
		return port == "" || (strings.HasPrefix(port, ":") && numericPort(port[1:]))
	}
	if i := strings.LastIndexByte(authority, ':'); i >= 0 {
		return numericPort(authority[i+1:])
	}
	return true
}

func numericPort(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// redactedError keeps the wrapped error reachable for errors.Is/errors.As but
// renders a redacted message wherever the joined check error is printed.
type redactedError struct{ err error }

func (e redactedError) Error() string { return redactErrorText(e.err.Error()) }
func (e redactedError) Unwrap() error { return e.err }

func redactError(err error) error {
	if err == nil {
		return nil
	}
	if urlErr, ok := err.(*url.Error); ok {
		return redactedError{err: sanitizeURLError(urlErr)}
	}
	var nested *url.Error
	if errors.As(err, &nested) {
		// A wrapper around a transport error. Keep only the redacted text: host
		// renderers recover the inner *url.Error through errors.As and print its
		// URL and cause verbatim, so an intact chain would leak again.
		return errors.New(redactErrorText(err.Error()))
	}
	return redactedError{err: err}
}

// sanitizeURLError copies a transport error with redacted URL text and cause.
func sanitizeURLError(urlErr *url.Error) error {
	reduced, ok := redactURL(urlErr.URL)
	cause := urlErr.Err
	if !ok {
		reduced = redactedURL
		if cause != nil {
			cause = errors.New(redactedURL)
		}
	} else if cause != nil {
		cause = errors.New(redactErrorText(cause.Error()))
	}
	return &url.Error{Op: urlErr.Op, URL: reduced, Err: cause}
}
