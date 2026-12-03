package updatecheck

import (
	"errors"
	"fmt"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRedactErrorTextRemovesURLCredentials(t *testing.T) {
	cases := []struct {
		name         string
		in           string
		wantContains []string
		wantAbsent   []string
	}{
		{
			name:         "user name token",
			in:           `Get "https://qa-npm-token-4c8d1e@127.0.0.1:1/esa-cli/latest": dial tcp 127.0.0.1:1: connect: connection refused`,
			wantContains: []string{`"https://127.0.0.1:1/esa-cli/latest"`, "connection refused"},
			wantAbsent:   []string{"qa-npm-token-4c8d1e"},
		},
		{
			name:         "signed query",
			in:           `Get "https://bucket.example/mseutil/linux/x86_64/mseutil?OSSAccessKeyId=AK&Expires=1&Signature=SECRET": EOF`,
			wantContains: []string{`https://bucket.example/mseutil/linux/x86_64/mseutil"`},
			wantAbsent:   []string{"OSSAccessKeyId", "Signature", "SECRET"},
		},
		{
			name:         "userinfo and fragment",
			in:           `Get "https://user:pass@host.example/a/b#frag": timeout`,
			wantContains: []string{"https://host.example/a/b"},
			wantAbsent:   []string{"user:pass", "#frag"},
		},
		{
			name:         "unparsable escape in userinfo",
			in:           `Get "https://qa-npm-token-4c8d1e%ZZ@127.0.0.1:1/esa-cli/latest": parse "https://qa-npm-token-4c8d1e%ZZ@127.0.0.1:1/esa-cli/latest": invalid URL escape "%ZZ"`,
			wantContains: []string{redactedURL},
			wantAbsent:   []string{"qa-npm-token-4c8d1e"},
		},
		{
			name:         "missing host with userinfo",
			in:           `Get "https://qa-token-4c8d1e@/esa-cli/latest": http: no Host in request URL`,
			wantContains: []string{`Get "https:///esa-cli/latest"`, "no Host in request URL"},
			wantAbsent:   []string{"qa-token-4c8d1e"},
		},
		{
			name:         "unparsable escape in password",
			in:           `Get "https://user:p%zzss@host.example/x": boom`,
			wantContains: []string{redactedURL},
			wantAbsent:   []string{"user:p%zzss", "p%zzss"},
		},
		{
			name:         "slash in password",
			in:           `parse "https://user4:QaTokSlash/Ab9XyZ@127.0.0.1:1/esa-cli/latest": invalid port ":QaTokSlash" after host`,
			wantContains: []string{redactedURL},
			wantAbsent:   []string{"QaTokSlash", "Ab9XyZ", "user4"},
		},
		{
			name:         "hash in password",
			in:           `parse "https://user5:QaTokHash#Ab9XyZ@127.0.0.1:1": invalid port ":QaTokHash" after host`,
			wantContains: []string{redactedURL},
			wantAbsent:   []string{"QaTokHash", "Ab9XyZ", "user5"},
		},
		{
			name:         "query in password",
			in:           `Get "https://user6:QaTokQuery?ss@127.0.0.1:1/x": boom`,
			wantContains: []string{redactedURL},
			wantAbsent:   []string{"QaTokQuery"},
		},
		{
			name:         "space in password",
			in:           `Get "https://user7:QaTokSpace ss@127.0.0.1:1/x": invalid character " " in host name`,
			wantContains: []string{redactedURL},
			wantAbsent:   []string{"QaTokSpace", "user7"},
		},
		{
			name:         "truncated userinfo without at sign",
			in:           `parse "https://user8:QaTokCut": invalid port ":QaTokCut" after host`,
			wantContains: []string{redactedURL},
			wantAbsent:   []string{"QaTokCut", "user8"},
		},
		{
			name:         "at sign in password",
			in:           `Get "https://user9:QaTok@At@127.0.0.1:1/x": boom`,
			wantContains: []string{"https://127.0.0.1:1/x"},
			wantAbsent:   []string{"QaTok@At", "user9"},
		},
		{
			name:         "ipv6 host without userinfo",
			in:           `Get "https://[::1]:8080/x?token=SECRET": EOF`,
			wantContains: []string{"https://[::1]:8080/x"},
			wantAbsent:   []string{"token=SECRET"},
		},
		{
			name:         "multiple urls",
			in:           `first "https://tok@a.example/x" then "http://b.example/y?token=z"`,
			wantContains: []string{"https://a.example/x", "http://b.example/y"},
			wantAbsent:   []string{"tok@", "token=z"},
		},
		{
			name:         "plain text stays intact",
			in:           "npm registry HTTP 500 for esa-cli",
			wantContains: []string{"npm registry HTTP 500 for esa-cli"},
		},
		{
			name:         "address without scheme stays intact",
			in:           "dial tcp 127.0.0.1:1: connect: connection refused",
			wantContains: []string{"dial tcp 127.0.0.1:1: connect: connection refused"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := redactErrorText(tc.in)
			for _, want := range tc.wantContains {
				require.Contains(t, got, want)
			}
			for _, absent := range tc.wantAbsent {
				require.NotContains(t, got, absent)
			}
			require.Equal(t, got, redactErrorText(got), "redaction must be idempotent")
		})
	}
}

func TestRedactErrorPreservesCause(t *testing.T) {
	sentinel := errors.New(`dial "https://token@host.example/v1": refused`)
	err := fmt.Errorf("wrap: %w", redactError(sentinel))

	require.True(t, errors.Is(err, sentinel), "the original cause must stay reachable")
	require.NotContains(t, err.Error(), "token@")
	require.Contains(t, err.Error(), "host.example/v1")
}

func TestRedactURLHandlesTokensWithoutScheme(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "plain word", in: "no-scheme", want: "no-scheme"},
		{name: "socket address", in: "dial tcp 127.0.0.1:1", want: "dial tcp 127.0.0.1:1"},
		{name: "userinfo with port", in: "https://user:pass@host.example:8443/a", want: "https://host.example:8443/a"},
		{name: "query and fragment", in: "https://host.example/a?x=1#f", want: "https://host.example/a"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := redactURL(tc.in)
			require.True(t, ok)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestPlainAuthorityBounds(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{in: "", want: true},
		{in: "/esa-cli/latest", want: true},
		{in: "host.example", want: true},
		{in: "host.example:8080", want: true},
		{in: "host.example:8o80", want: false},
		{in: "[::1]", want: true},
		{in: "[::1]:8080", want: true},
		{in: "[::1]:http", want: false},
		{in: "[::1", want: false},
		{in: "user:pa", want: false},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, plainAuthority(tc.in), "plainAuthority(%q)", tc.in)
	}
	require.True(t, numericPort("8080"))
	require.False(t, numericPort(""))
	require.False(t, numericPort("8a"))
	require.False(t, numericPort("8080 "))
}

func TestRedactErrorSanitizesTransportChain(t *testing.T) {
	require.Nil(t, redactError(nil))

	unparsable := &url.Error{
		Op:  "Get",
		URL: "https://user4:QaTokSlash/Ab9XyZ@127.0.0.1:1/esa-cli/latest",
		Err: errors.New(`invalid port ":QaTokSlash" after host`),
	}
	got := redactError(unparsable)
	var urlErr *url.Error
	require.True(t, errors.As(got, &urlErr))
	require.NotContains(t, urlErr.Error(), "QaTokSlash")
	require.NotContains(t, urlErr.URL, "QaTokSlash")
	require.Contains(t, urlErr.Error(), redactedURL)

	parseable := &url.Error{
		Op:  "Get",
		URL: "https://qa-token-4c8d1e@127.0.0.1:1/esa-cli/latest",
		Err: errors.New("dial tcp 127.0.0.1:1: connect: connection refused"),
	}
	clean := redactError(parseable)
	var cleanErr *url.Error
	require.True(t, errors.As(clean, &cleanErr))
	require.Equal(t, "https://127.0.0.1:1/esa-cli/latest", cleanErr.URL)
	require.NotContains(t, cleanErr.Error(), "qa-token-4c8d1e")
	require.Contains(t, cleanErr.Error(), "connection refused")

	noCause := redactError(&url.Error{Op: "Get", URL: "https://qa-token-4c8d1e@host.example/x"})
	require.NotContains(t, noCause.Error(), "qa-token-4c8d1e")
	require.Contains(t, noCause.Error(), "https://host.example/x")

	unparsableNoCause := redactError(&url.Error{Op: "Get", URL: "https://user:QaTokSlash/Ab@h:1/x"})
	require.Contains(t, unparsableNoCause.Error(), redactedURL)

	// A wrapper whose text still embeds the unparsable URL collapses to the
	// placeholder as a whole; nothing from the credential may survive.
	wrapped := fmt.Errorf("esa-cli: %w", unparsable)
	flat := redactError(wrapped)
	require.Equal(t, redactedURL, flat.Error())
	require.False(t, errors.As(flat, new(*url.Error)))
}

// The batch extension update renders stored error text outside this package,
// so RedactErrorText exposes the same reduction for that output.
func TestRedactErrorTextExportedWrapper(t *testing.T) {
	msg := RedactErrorText(`Get "https://user:secret@example.com/pkg.tgz?Signature=x": 503`)
	require.Contains(t, msg, "https://example.com/pkg.tgz")
	for _, secret := range []string{"secret", "user:", "Signature"} {
		require.NotContains(t, msg, secret)
	}
}
