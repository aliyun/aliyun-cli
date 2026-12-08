// Copyright (c) 2009-present, Alibaba Cloud All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package useragent implements the SDK/CLI User-Agent 1.0.0 wire format:
// one official `acua` block plus an optional customer `acuc` block.
package useragent

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	OfficialVersion = "1.0.0"
	CustomerVersion = "0.1"

	maxCustomLen = 256
)

// Fields holds the CLI-applicable official fields in the canonical order used
// for serialization. Empty values are omitted. The protocol treats key order as
// insignificant; a fixed order keeps output stable across calls.
type Fields struct {
	C    string
	R    string
	G    string
	GV   string
	RV   string
	L    string
	D    string
	SG   string
	PV   string
	A    string
	CP   string
	F    string
	EP   string
	AS   string
	MS   string
	AMCP string
	AC   string
}

// Build returns the official and customer blocks, e.g.
// "acua/1.0.0 (c=3.3.0;r=i;a=q) acuc/0.1 (team/blue)".
// It returns an empty string when no official field is present.
func Build(f Fields, custom string) string {
	parts := make([]string, 0, 18)
	for _, kv := range [][2]string{
		{"c", f.C},
		{"r", f.R},
		{"g", f.G},
		{"gv", f.GV},
		{"rv", f.RV},
		{"l", f.L},
		{"d", f.D},
		{"sg", f.SG},
		{"pv", f.PV},
		{"a", f.A},
		{"cp", f.CP},
		{"f", f.F},
		{"ep", f.EP},
		{"as", f.AS},
		{"ms", f.MS},
		{"amcp", f.AMCP},
		{"ac", f.AC},
	} {
		if kv[1] == "" {
			continue
		}
		value := kv[1]
		switch kv[0] {
		case "a", "cp", "f":
			value = validListValue(kv[0], kv[1])
			if value == "" {
				continue
			}
			value = EncodeList(value)
		default:
			value = validTextValue(kv[0], kv[1])
			if value == "" {
				continue
			}
			value = EncodeValue(value)
		}
		parts = append(parts, kv[0]+"="+value)
	}
	if len(parts) == 0 {
		return ""
	}
	out := "acua/" + OfficialVersion + " (" + strings.Join(parts, ";") + ")"
	if custom = strings.TrimSpace(custom); custom != "" {
		out += " acuc/" + CustomerVersion + " (" + EncodeCustom(custom) + ")"
	}
	return out
}

// EncodeValue applies the official text escaping: ASCII letters, digits and
// "._~:/+@-" stay verbatim; every other UTF-8 byte becomes uppercase %HH.
func EncodeValue(value string) string {
	if value == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(value))
	for i := 0; i < len(value); i++ {
		c := value[i]
		if isValueByte(c) {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

// EncodeList escapes each comma-separated element as a text value and keeps
// the commas that separate enum codes or chain steps.
func EncodeList(value string) string {
	items := strings.Split(value, ",")
	for i, item := range items {
		items[i] = EncodeValue(item)
	}
	return strings.Join(items, ",")
}

// ValidOfficialText reports whether value may be reported as official text:
// valid UTF-8 without C0/C1 control characters or DEL.
func ValidOfficialText(value string) bool {
	if !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return false
		}
	}
	return true
}

// invalidFallback maps an invalid official value to the field's unknown or
// missing rule. Fields without a defined unknown value are omitted.
func invalidFallback(key string) string {
	switch key {
	case "a", "cp", "ep", "as", "ms", "sg", "pv":
		return "u"
	}
	return ""
}

func validTextValue(key, value string) string {
	if !ValidOfficialText(value) {
		return invalidFallback(key)
	}
	return value
}

func validListValue(key, value string) string {
	for _, item := range strings.Split(value, ",") {
		if !ValidOfficialText(item) {
			return invalidFallback(key)
		}
	}
	return value
}

func isValueByte(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	switch c {
	case '.', '_', '~', ':', '/', '+', '@', '-':
		return true
	}
	return false
}

// EncodeExternalToken escapes a caller-supplied token such as a vendor name so
// it can never introduce a space or parenthesis that would look like another
// official block. Only unreserved characters stay verbatim.
func EncodeExternalToken(value string) string {
	if len(value) > maxCustomLen {
		value = value[:maxCustomLen]
	}
	var b strings.Builder
	b.Grow(len(value))
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
			b.WriteByte(c)
		case c == '.', c == '_', c == '~', c == '-':
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// EncodeCustom escapes only the characters that could break the acuc block.
// Callers must sanitize the input to printable ASCII first.
func EncodeCustom(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for i := 0; i < len(value); i++ {
		switch c := value[i]; c {
		case '%':
			b.WriteString("%25")
		case '(':
			b.WriteString("%28")
		case ')':
			b.WriteString("%29")
		case '\\':
			b.WriteString("%5C")
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// SanitizeCustom truncates to 256 bytes and keeps printable ASCII only.
func SanitizeCustom(raw string) string {
	if len(raw) > maxCustomLen {
		raw = raw[:maxCustomLen]
	}
	buf := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		if c := raw[i]; c >= 0x20 && c <= 0x7E {
			buf = append(buf, c)
		}
	}
	return string(buf)
}

// JoinCustom sanitizes each customer input, drops empty ones and joins them
// with a single space. The caller supplies the inputs in contract order.
func JoinCustom(inputs ...string) string {
	parts := make([]string, 0, len(inputs))
	for _, input := range inputs {
		if s := strings.TrimSpace(SanitizeCustom(input)); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " ")
}

// EncodeSet deduplicates and sorts codes in ASCII ascending order, then joins
// them with commas. Used for `a` (agent) and `f` (features).
func EncodeSet(values []string) string {
	if len(values) == 0 {
		return ""
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

// EncodeChain keeps the credential chain order and duplicates.
func EncodeChain(parts []string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ",")
}
