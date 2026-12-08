package useragent

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEncodeValue_OfficialText(t *testing.T) {
	assert.Equal(t, "x%3By", EncodeValue("x;y"))
	assert.Equal(t, "x%253By", EncodeValue("x%3By"))
	assert.Equal(t, "a%20b", EncodeValue("a b"))
	assert.Equal(t, "%E4%B8%AD", EncodeValue("中"))
	assert.Equal(t, "A-Z.a_z~1:2/3+4@5", EncodeValue("A-Z.a_z~1:2/3+4@5"))
}

func TestBuild_DegradesInvalidOfficialText(t *testing.T) {
	assert.Equal(t, "acua/1.0.0 (gv=1)", Build(Fields{G: "bad\n\xff", GV: "1"}, ""))
	assert.Equal(t, "", Build(Fields{C: "bad\x01"}, ""))
	assert.Equal(t, "acua/1.0.0 (c=1;a=u)", Build(Fields{C: "1", A: "c,\n"}, ""))
	assert.Equal(t, "acua/1.0.0 (c=1;ep=u)", Build(Fields{C: "1", EP: "x\xff"}, ""))
	assert.Equal(t, "acua/1.0.0 (c=1;as=u)", Build(Fields{C: "1", AS: "\x7f"}, ""))
	assert.Equal(t, "acua/1.0.0 (c=1;sg=u;pv=u)", Build(Fields{C: "1", SG: "\n", PV: "\xff"}, ""))
	assert.Equal(t, "acua/1.0.0 (c=1;cp=u)", Build(Fields{C: "1", CP: "c,\x00"}, ""))
}

func TestEncodeCustom_EscapesBlockDelimiters(t *testing.T) {
	assert.Equal(t, "team/blue %28test%29;a=d", EncodeCustom("team/blue (test);a=d"), "semicolon stays, parentheses escaped")
	assert.Equal(t, "100%25", EncodeCustom("100%"))
	assert.Equal(t, "a%5Cb", EncodeCustom(`a\b`))
}

func TestBuild_PluginField(t *testing.T) {
	got := Build(Fields{C: "3.3.0", R: "i", G: "x;y"}, "")
	assert.Equal(t, "acua/1.0.0 (c=3.3.0;r=i;g=x%3By)", got)
}

func TestBuild_LiteralPercent(t *testing.T) {
	got := Build(Fields{C: "3.3.0", R: "i", G: "x%3By"}, "")
	assert.Contains(t, got, "g=x%253By")
}

func TestBuild_CustomText(t *testing.T) {
	got := Build(Fields{C: "3.3.0", R: "i", A: "q"}, "team/blue (test);a=d")
	assert.Equal(t, "acua/1.0.0 (c=3.3.0;r=i;a=q) acuc/0.1 (team/blue %28test%29;a=d)", got)
}

func TestBuild_CustomTextCannotOpenSecondBlock(t *testing.T) {
	got := Build(Fields{C: "3.3.0", R: "i"}, "team) acua/1.0.0 (a=d")
	assert.Equal(t, "acua/1.0.0 (c=3.3.0;r=i) acuc/0.1 (team%29 acua/1.0.0 %28a=d)", got)
	assert.Equal(t, 1, strings.Count(got, "acua/1.0.0 ("), "only the top-level block opens acua")
	assert.Equal(t, 1, strings.Count(got, "acuc/0.1 ("))
}

func TestBuild_Empty(t *testing.T) {
	assert.Equal(t, "", Build(Fields{}, "ignored"))
}

func TestBuild_NoDuplicateKeys(t *testing.T) {
	got := Build(Fields{C: "1", R: "m", G: "p", GV: "2", RV: "0.1.0", L: "Go/1", D: "d", SG: "2", PV: "n", A: "q", CP: "c,a", F: "p", EP: "p", AS: "n", MS: "b", AMCP: "y", AC: "n"}, "")
	assert.Equal(t, 1, strings.Count(got, "(c=1"), "c")
	for _, key := range []string{"r=", "g=", "gv=", "rv=", "l=", "d=", "sg=", "pv=", "a=", "cp=", "f=", "ep=", "as=", "ms=", "amcp=", "ac="} {
		assert.Equal(t, 1, strings.Count(got, ";"+key), key)
	}
}

func TestBuild_ListSeparatorsStayLiteral(t *testing.T) {
	got := Build(Fields{C: "3.3.0", R: "i", A: "c,r", CP: "c,a,r,t,r,t", F: "p,w"}, "")
	assert.Equal(t, "acua/1.0.0 (c=3.3.0;r=i;a=c,r;cp=c,a,r,t,r,t;f=p,w)", got)
}

func TestBuild_PluginNameIsEscaped(t *testing.T) {
	assert.Equal(t, "acua/1.0.0 (g=x%3By;gv=1)", Build(Fields{G: "x;y", GV: "1"}, ""))
	assert.Equal(t, "acua/1.0.0 (g=x%253By;gv=1)", Build(Fields{G: "x%3By", GV: "1"}, ""))
}

func TestEncodeExternalToken(t *testing.T) {
	assert.Equal(t, "team-blue_1.0~x", EncodeExternalToken("team-blue_1.0~x"))
	assert.Equal(t, "x%20acua%2F1.0.0%20%28a%3Dd%29", EncodeExternalToken("x acua/1.0.0 (a=d)"))
	assert.Equal(t, "a%5Cb%2Fc", EncodeExternalToken(`a\b/c`))
	assert.Len(t, EncodeExternalToken(strings.Repeat("v", 300)), 256)
}

func TestEncodeSet_DedupSort(t *testing.T) {
	assert.Equal(t, "a,c", EncodeSet([]string{"c", "a", "c"}))
	assert.Equal(t, "p,w", EncodeSet([]string{"w", "p"}))
}

func TestEncodeChain_KeepsOrderAndDuplicates(t *testing.T) {
	assert.Equal(t, "c,a,r,t,r,t", EncodeChain([]string{"c", "a", "r", "t", "r", "t"}))
}

func TestSanitizeAndJoinCustom(t *testing.T) {
	assert.Equal(t, "abc", SanitizeCustom("a\x00b\nc"))
	long := strings.Repeat("a", 300)
	assert.Len(t, SanitizeCustom(long), 256)
	assert.Equal(t, "env flag config", JoinCustom(" env ", "", "flag", "config"))
	assert.Equal(t, "a b", JoinCustom("a", "b"))
}
