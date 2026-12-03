package extension

import (
	"regexp"
	"strconv"
	"strings"
)

// pep440Pattern matches the public version grammar of PEP 440: an optional
// epoch, the release segment, and optional pre-release, post-release, dev and
// local segments. Input is lowercased before matching, so casing and separators
// ("1.0RC1", "1.0-rc1", "1.0_rc1") are normalized here.
var pep440Pattern = regexp.MustCompile(
	`^v?(?:(\d+)!)?(\d+(?:\.\d+)*)` +
		`(?:[-_.]?(a|b|c|rc|alpha|beta|pre|preview)[-_.]?(\d*))?` +
		`(?:-(\d+)|[-_.]?(post|rev|r)[-_.]?(\d*))?` +
		`(?:[-_.]?(dev)[-_.]?(\d*))?` +
		`(?:\+([a-z0-9]+(?:[-_.][a-z0-9]+)*))?$`)

// pep440Pre ranks the pre-release segment. A dev-only release sorts below every
// pre-release, and a release without a pre segment sorts above them.
const (
	pep440PreDevOnly = -1
	pep440PreFinal   = 3
)

type pep440Pre struct {
	rank int
	num  int
}

type pep440LocalPart struct {
	numeric bool
	num     int
	text    string
}

type pep440Version struct {
	epoch   int
	release []int
	pre     *pep440Pre
	post    *int
	dev     *int
	local   []pep440LocalPart
}

// Pep440Compare orders Python package versions using PEP 440 precedence. It is
// assigned to Spec.Compare by extensions whose version values come from pip or
// PyPI, so pre-releases ("1.6.5b2", "1.0.0rc1") no longer fall back to the
// semantic-version parser and report as incomparable. Unparseable input is
// reported as not comparable, which callers must surface as an unknown state
// rather than "up to date". Numeric segments beyond int64 are also treated as
// incomparable instead of being ordered incorrectly.
func Pep440Compare(current, latest string) (int, bool) {
	c, ok := parsePep440(current)
	if !ok {
		return 0, false
	}
	l, ok := parsePep440(latest)
	if !ok {
		return 0, false
	}
	return c.compare(l), true
}

func parsePep440(v string) (pep440Version, bool) {
	var out pep440Version
	m := pep440Pattern.FindStringSubmatch(strings.ToLower(strings.TrimSpace(v)))
	if m == nil {
		return out, false
	}
	if m[1] != "" {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			return out, false
		}
		out.epoch = n
	}
	for _, part := range strings.Split(m[2], ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return out, false
		}
		out.release = append(out.release, n)
	}
	for len(out.release) > 1 && out.release[len(out.release)-1] == 0 {
		out.release = out.release[:len(out.release)-1]
	}
	if m[3] != "" {
		rank := 0
		switch m[3] {
		case "b", "beta":
			rank = 1
		case "c", "rc", "pre", "preview":
			rank = 2
		}
		num := 0
		if m[4] != "" {
			n, err := strconv.Atoi(m[4])
			if err != nil {
				return out, false
			}
			num = n
		}
		out.pre = &pep440Pre{rank: rank, num: num}
	}
	if m[5] != "" || m[6] != "" {
		num := 0
		if raw := m[5] + m[7]; raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil {
				return out, false
			}
			num = n
		}
		out.post = &num
	}
	if m[8] != "" {
		num := 0
		if m[9] != "" {
			n, err := strconv.Atoi(m[9])
			if err != nil {
				return out, false
			}
			num = n
		}
		out.dev = &num
	}
	if m[10] != "" {
		for _, part := range strings.FieldsFunc(m[10], func(r rune) bool {
			return r == '.' || r == '-' || r == '_'
		}) {
			if n, err := strconv.Atoi(part); err == nil {
				out.local = append(out.local, pep440LocalPart{numeric: true, num: n})
				continue
			}
			out.local = append(out.local, pep440LocalPart{text: part})
		}
	}
	return out, true
}

func (v pep440Version) compare(other pep440Version) int {
	if c := cmpInt(v.epoch, other.epoch); c != 0 {
		return c
	}
	if c := cmpPep440Release(v.release, other.release); c != 0 {
		return c
	}
	if c := cmpPep440Pre(v.preKey(), other.preKey()); c != 0 {
		return c
	}
	if c := cmpOptionalInt(v.post, other.post); c != 0 {
		return c
	}
	if c := cmpPep440Dev(v.dev, other.dev); c != 0 {
		return c
	}
	return cmpPep440Local(v.local, other.local)
}

func (v pep440Version) preKey() pep440Pre {
	if v.pre != nil {
		return *v.pre
	}
	if v.post == nil && v.dev != nil {
		return pep440Pre{rank: pep440PreDevOnly}
	}
	return pep440Pre{rank: pep440PreFinal}
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

// cmpPep440Release compares release segments, padding the shorter one with
// zeros so "1.0.0" and "1" are equal, as PEP 440 requires.
func cmpPep440Release(a, b []int) int {
	n := len(a)
	if len(b) > n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		var av, bv int
		if i < len(a) {
			av = a[i]
		}
		if i < len(b) {
			bv = b[i]
		}
		if c := cmpInt(av, bv); c != 0 {
			return c
		}
	}
	return 0
}

func cmpPep440Pre(a, b pep440Pre) int {
	if c := cmpInt(a.rank, b.rank); c != 0 {
		return c
	}
	return cmpInt(a.num, b.num)
}

func cmpOptionalInt(a, b *int) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	}
	return cmpInt(*a, *b)
}

// cmpPep440Dev orders dev segments: a dev release precedes the same release
// without one, while a higher dev number comes later.
func cmpPep440Dev(a, b *int) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	return cmpInt(*a, *b)
}

func cmpPep440Local(a, b []pep440LocalPart) int {
	if len(a) == 0 || len(b) == 0 {
		// PEP 440 orders a local version above the same public version.
		return cmpInt(len(a), len(b))
	}
	for i := 0; i < len(a) && i < len(b); i++ {
		if c := cmpPep440LocalPart(a[i], b[i]); c != 0 {
			return c
		}
	}
	return cmpInt(len(a), len(b))
}

func cmpPep440LocalPart(a, b pep440LocalPart) int {
	if a.numeric != b.numeric {
		// Numeric local segments sort above alphabetic ones.
		if a.numeric {
			return 1
		}
		return -1
	}
	if a.numeric {
		return cmpInt(a.num, b.num)
	}
	return strings.Compare(a.text, b.text)
}
