package openapi

import (
	"bytes"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/canonicalmeta"
	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/cli/plugin"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/aliyun/aliyun-cli/v3/meta"
	"github.com/aliyun/aliyun-cli/v3/sysconfig/aimode"
	"github.com/stretchr/testify/require"
)

// newTwoArgsVersionFixture builds a restful product whose default version (v1)
// and pinned version (v2) expose the same API name with different method, path
// and parameters, plus an API that only exists in v1.
func newTwoArgsVersionFixture(t *testing.T) (*Commando, *cli.Context, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	c, ctx, stdout, stderr := newCanonicalHelpTestContext(t)
	config.AddFlags(ctx.Flags())
	writeOssTestConfig(t, ctx)
	c.profile = config.Profile{
		Language: "en", Mode: config.AK, AccessKeyId: "id", AccessKeySecret: "secret",
		RegionId: "cn-hangzhou", Endpoint: "service.test",
	}
	c.pluginLoaded, c.localLoaded = true, true
	c.localManifest = &plugin.LocalManifest{Plugins: map[string]plugin.LocalPlugin{}}
	// The routing preflight would otherwise validate against canonical testdata
	// instead of this fixture's metadata.
	c.library.helpRepo = nil
	ctx.SetUnknownFlags(cli.NewFlagSet())

	repo, err := meta.MockLoadRepository([]meta.Product{{
		Code: "demo", Version: "v1", ApiStyle: "restful",
		ApiNames: []string{"CreateReport", "CreateTask"}, GlobalEndpoint: "local.test",
	}})
	require.NoError(t, err)
	canonical := newFakeCanonicalRepo()
	canonical.AddVersionIndex("demo", "v1", &canonicalmeta.VersionIndex{
		Style: "restful", Version: "v1",
		APIs: map[string]canonicalmeta.VersionAPIEntry{"CreateReport": {}, "CreateTask": {}},
	})
	canonical.AddVersionIndex("demo", "v2", &canonicalmeta.VersionIndex{
		Style: "restful", Version: "v2",
		APIs: map[string]canonicalmeta.VersionAPIEntry{"CreateReport": {}, "CreatePanel": {}},
	})
	// v3 is a known style with no local API index, so a pinned miss has no
	// version-scoped candidates to recommend.
	canonical.AddVersionIndex("demo", "v3", &canonicalmeta.VersionIndex{Style: "restful", Version: "v3"})
	// v4 has more prefix candidates than the suggestion limit, so a pinned miss
	// exercises the overflow hint.
	canonical.AddVersionIndex("demo", "v4", &canonicalmeta.VersionIndex{
		Style: "restful", Version: "v4",
		APIs: map[string]canonicalmeta.VersionAPIEntry{
			"DescribeA": {}, "DescribeB": {}, "DescribeC": {}, "DescribeD": {},
			"DescribeE": {}, "DescribeF": {}, "DescribeG": {},
		},
	})
	canonical.AddAPI("demo", "v1", &canonicalmeta.API{
		Name: "CreateReport", Method: "GET", PathPattern: "/v1/reports", Protocol: "HTTPS",
		Parameters: []canonicalmeta.Parameter{{Name: "scope", RawName: "Scope", Type: "string", Location: "query"}},
	})
	canonical.AddAPI("demo", "v2", &canonicalmeta.API{
		Name: "CreateReport", Method: "PATCH", PathPattern: "/v2/reports", Protocol: "HTTPS",
		Parameters: []canonicalmeta.Parameter{{Name: "mode", RawName: "Mode", Type: "string", Location: "query"}},
	})
	canonical.AddAPI("demo", "v1", &canonicalmeta.API{
		Name: "CreateTask", Method: "POST", PathPattern: "/v1/tasks", Protocol: "HTTPS",
		Parameters: []canonicalmeta.Parameter{{Name: "bucket", RawName: "Bucket", Type: "string", Location: "query"}},
	})
	canonical.AddAPI("demo", "v2", &canonicalmeta.API{Name: "CreatePanel", Method: "POST", PathPattern: "/v2/panels", Protocol: "HTTPS"})
	c.library.builtinRepo, c.library.canonicalRepo = repo, canonical

	CliDryRunFlag(ctx.Flags()).SetAssigned(true)
	return c, ctx, stdout, stderr
}

func pinVersion(ctx *cli.Context, version string, force bool) {
	VersionFlag(ctx.Flags()).SetAssigned(true)
	VersionFlag(ctx.Flags()).SetValue(version)
	if force {
		ForceFlag(ctx.Flags()).SetAssigned(true)
	}
}

func TestRestfulTwoArgsPinnedVersionResolvesVersionedAPI(t *testing.T) {
	c, ctx, stdout, _ := newTwoArgsVersionFixture(t)
	pinVersion(ctx, "v2", true)
	assignLegacyUnknown(t, ctx, "Mode", "fast")

	require.NoError(t, c.main(ctx, []string{"demo", "CreateReport"}))
	output := stdout.String()
	require.Contains(t, output, "PATCH")
	require.Contains(t, output, "/v2/reports")
	require.Contains(t, output, "Mode = fast")
	require.NotContains(t, output, "/v1/reports")
}

func TestRestfulTwoArgsPinnedVersionFeedsInvoker(t *testing.T) {
	c, ctx, _, _ := newTwoArgsVersionFixture(t)
	pinVersion(ctx, "v2", true)
	ctx.Command().Name = "CreateReport"

	invoker, err := c.createInvoker(ctx, "demo", "PATCH", "/v2/reports")
	require.NoError(t, err)
	restful, ok := invoker.(*RestfulInvoker)
	require.True(t, ok)
	require.NotNil(t, restful.api)
	require.Equal(t, "/v2/reports", restful.api.PathPattern)
	require.NotNil(t, restful.api.FindLegacyParameter("Mode"))
	require.Nil(t, restful.api.FindLegacyParameter("Scope"))
}

func TestRestfulTwoArgsPinnedVersionFallsBackToRestfulDefault(t *testing.T) {
	c, ctx, stdout, _ := newTwoArgsVersionFixture(t)
	pinVersion(ctx, "v2", true)
	assignLegacyUnknown(t, ctx, "Bucket", "b1")

	// CreateTask exists only in the default v1. A pinned v2 miss must fall back
	// to the RESTful default definition (method/path AND parameters) instead of
	// failing closed or continuing with an empty method/path.
	require.NoError(t, c.main(ctx, []string{"demo", "CreateTask"}))
	output := stdout.String()
	require.Contains(t, output, "POST")
	require.Contains(t, output, "/v1/tasks")
	require.Contains(t, output, "Bucket = b1")
	require.NotContains(t, output, "/v2/")
}

func TestRestfulTwoArgsPinnedVersionFallbackFeedsInvoker(t *testing.T) {
	c, ctx, _, _ := newTwoArgsVersionFixture(t)
	pinVersion(ctx, "v2", true)
	ctx.Command().Name = "CreateTask"

	invoker, err := c.createInvoker(ctx, "demo", "POST", "/v1/tasks")
	require.NoError(t, err)
	restful, ok := invoker.(*RestfulInvoker)
	require.True(t, ok)
	require.NotNil(t, restful.api)
	// The definition (and its parameter set) comes from the default v1 fallback...
	require.Equal(t, "/v1/tasks", restful.api.PathPattern)
	require.NotNil(t, restful.api.FindLegacyParameter("Bucket"))
	// ...while the request still targets the pinned version, not the fallback.
	require.Equal(t, "v2", restful.getRequest().Version)
}

func TestRestfulTwoArgsWithoutPinKeepsDefaultVersion(t *testing.T) {
	for name, setup := range map[string]func(*cli.Context){
		"default":               func(*cli.Context) {},
		"force only":            func(ctx *cli.Context) { ForceFlag(ctx.Flags()).SetAssigned(true) },
		"version without force": func(ctx *cli.Context) { pinVersion(ctx, "v2", false) },
	} {
		t.Run(name, func(t *testing.T) {
			c, ctx, stdout, _ := newTwoArgsVersionFixture(t)
			setup(ctx)
			assignLegacyUnknown(t, ctx, "Scope", "all")

			require.NoError(t, c.main(ctx, []string{"demo", "CreateReport"}))
			output := stdout.String()
			require.Contains(t, output, "GET")
			require.Contains(t, output, "/v1/reports")
			require.Contains(t, output, "Scope = all")
			require.NotContains(t, output, "/v2/reports")
		})
	}
}

func TestRestfulTwoArgsAPICOnlyInPinnedVersionResolves(t *testing.T) {
	c, ctx, stdout, _ := newTwoArgsVersionFixture(t)
	pinVersion(ctx, "v2", true)

	// CreatePanel exists only in the pinned version; the default version does
	// not define it. The two-args path must resolve it from v2 (mirrors the
	// tingwu CreateMeetingTrans case).
	require.NoError(t, c.main(ctx, []string{"demo", "CreatePanel"}))
	output := stdout.String()
	require.Contains(t, output, "POST")
	require.Contains(t, output, "/v2/panels")
}

func TestRestfulTwoArgsAPICOnlyInPinnedVersionNotInDefault(t *testing.T) {
	c, ctx, _, _ := newTwoArgsVersionFixture(t)

	// Without a pinned version the default (v1) lookup cannot see CreatePanel,
	// so the call does not silently resolve the pinned-version definition.
	err := c.main(ctx, []string{"demo", "CreatePanel"})
	require.Error(t, err)
}

const pinnedV2MissMessage = `"CreateGhost" is not a valid api for product "demo" version "v2".`

func TestLibraryGetVersionAPINamesScopesToPinnedVersionWithoutFallback(t *testing.T) {
	repo := newFakeCanonicalRepo()
	repo.AddVersionIndex("demo", "v2", &canonicalmeta.VersionIndex{
		Version: "v2", APIs: map[string]canonicalmeta.VersionAPIEntry{"CreateReport": {}},
	})
	lib := &Library{canonicalRepo: repo}

	require.Equal(t, []string{"CreateReport"}, lib.GetVersionAPINames("demo", "v2"))
	// No version, an unknown version, and a library without a canonical repo
	// all yield nil instead of the product-default API list.
	require.Nil(t, lib.GetVersionAPINames("demo", ""))
	require.Nil(t, lib.GetVersionAPINames("demo", "v3"))
	require.Nil(t, (&Library{}).GetVersionAPINames("demo", "v2"))
}

func TestRestfulTwoArgsPinnedVersionMissIsVersionedLocalError(t *testing.T) {
	c, ctx, _, _ := newTwoArgsVersionFixture(t)
	pinVersion(ctx, "v2", true)

	// CreateGhost is defined in neither the pinned v2 nor the default v1, so the
	// fallback is exhausted and the call reports a versioned local error.
	err := c.main(ctx, []string{"demo", "CreateGhost"})
	var apiErr *InvalidApiError
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, "v2", apiErr.Version)
	require.Equal(t, pinnedV2MissMessage, err.Error())
	// A pinned miss must not fall back to the default-version Help hint.
	require.NotContains(t, err.Error(), "aliyun help")
	require.NotContains(t, err.Error(), "--help-search")
	// The suggestible path is what maps the error to exit code 2 in normal mode.
	var suggestible cli.SuggestibleError
	require.ErrorAs(t, err, &suggestible)
	for _, name := range suggestible.GetSuggestions() {
		require.Contains(t, []string{"CreatePanel", "CreateReport"}, name)
	}
	require.True(t, cli.IsAIRecoveryEligible(err))
}

func TestRestfulTwoArgsPinnedVersionMissWithoutCandidatesOmitsSuggestions(t *testing.T) {
	c, ctx, _, _ := newTwoArgsVersionFixture(t)
	pinVersion(ctx, "v3", true)

	err := c.main(ctx, []string{"demo", "CreatePanel"})
	var apiErr *InvalidApiError
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, "v3", apiErr.Version)
	// v3 has no local API index, so there is nothing to recommend and the
	// default-version candidates must not leak in.
	require.Empty(t, apiErr.GetSuggestions())
	require.Empty(t, apiErr.AgentSuggestions())
	require.Contains(t, err.Error(), `version "v3"`)
}

func TestRestfulTwoArgsPinnedVersionOverflowHintStaysOnPinnedVersion(t *testing.T) {
	c, ctx, stdout, _ := newTwoArgsVersionFixture(t)
	pinVersion(ctx, "v4", true)

	err := c.main(ctx, []string{"demo", "Des"})
	var apiErr *InvalidApiError
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, "v4", apiErr.Version)
	require.Equal(t, `"Des" is not a valid api for product "demo" version "v4".`, err.Error())

	var suggestible cli.SuggestibleError
	require.ErrorAs(t, err, &suggestible)
	// The overflow hint is the command the user is told to run; it must stay
	// on the pinned version instead of the product-default API list.
	require.Equal(t, []string{
		"DescribeA", "DescribeB", "DescribeC", "DescribeD", "DescribeE",
		"... and 2 more, run `aliyun demo --version v4 --help-search Des`",
	}, suggestible.GetSuggestions())
	require.Empty(t, stdout.String())
}

func TestRestfulTwoArgsPinnedVersionMissNormalizesToAgentError(t *testing.T) {
	c, ctx, _, _ := newTwoArgsVersionFixture(t)
	pinVersion(ctx, "v2", true)
	t.Setenv(aimode.EnvAIMode, "1")

	rawErr := c.main(ctx, []string{"demo", "CreateGhost"})
	normalized := c.finishCommandRun(ctx, []string{"demo", "CreateGhost", "--version", "v2", "--force"}, rawErr)

	var agentErr *cli.AgentError
	require.ErrorAs(t, normalized, &agentErr)
	envelope := agentErr.Envelope()
	require.Equal(t, cli.AgentErrorSchemaVersion, envelope.SchemaVersion)
	require.Equal(t, pinnedV2MissMessage, envelope.Message)
	require.Equal(t, "inspect_product_help", envelope.Recovery.Action)
	require.Equal(t, "aliyun demo --version v2 --help", envelope.Recovery.Command)
	require.NotContains(t, envelope.DidYouMean, "CreateTask")
	for _, name := range envelope.DidYouMean {
		require.Contains(t, []string{"CreatePanel", "CreateReport"}, name)
	}
	require.Equal(t, 2, agentErr.ExitCode())
}

func TestRestfulTwoArgsPinnedVersionMissServesJSONWithoutAIMode(t *testing.T) {
	c, ctx, _, _ := newTwoArgsVersionFixture(t)
	pinVersion(ctx, "v2", true)
	t.Setenv(aimode.EnvAIMode, "0")
	CliOutputFlag(ctx.Flags()).SetAssigned(true)
	CliOutputFlag(ctx.Flags()).SetValue("json")

	rawErr := c.main(ctx, []string{"demo", "CreateGhost"})
	args := []string{"demo", "CreateGhost", "--version", "v2", "--force", "--cli-output", "json"}
	normalized := c.finishCommandRun(ctx, args, rawErr)

	var agentErr *cli.AgentError
	require.ErrorAs(t, normalized, &agentErr)
	envelope := agentErr.Envelope()
	// Explicit JSON output outside AI mode keeps the unversioned wire format.
	require.Empty(t, envelope.SchemaVersion)
	require.Equal(t, pinnedV2MissMessage, envelope.Message)
	require.Equal(t, "aliyun demo --version v2 --help", envelope.Recovery.Command)
	require.Equal(t, 2, agentErr.ExitCode())
}

func TestSelectTwoArgsRestfulAPISelectionRule(t *testing.T) {
	canonical := newFakeCanonicalRepo()
	canonical.AddVersionIndex("demo", "v1", &canonicalmeta.VersionIndex{
		Style: "restful", Version: "v1",
		APIs: map[string]canonicalmeta.VersionAPIEntry{"CreateReport": {}, "Legacy": {}},
	})
	canonical.AddVersionIndex("demo", "v2", &canonicalmeta.VersionIndex{
		Style: "restful", Version: "v2",
		APIs: map[string]canonicalmeta.VersionAPIEntry{"CreateReport": {}},
	})
	canonical.AddAPI("demo", "v1", &canonicalmeta.API{Name: "CreateReport", Method: "GET", PathPattern: "/v1/reports"})
	canonical.AddAPI("demo", "v1", &canonicalmeta.API{Name: "Legacy", Method: "POST", PathPattern: "/v1/legacy"})
	canonical.AddAPI("demo", "v2", &canonicalmeta.API{Name: "CreateReport", Method: "PATCH", PathPattern: "/v2/reports"})

	builtin, err := meta.MockLoadRepository([]meta.Product{{
		Code: "demo", Version: "v1", ApiStyle: "restful", ApiNames: []string{"CreateReport", "Legacy"},
	}})
	require.NoError(t, err)
	lib := &Library{builtinRepo: builtin, canonicalRepo: canonical}

	// Pinned hit uses the pinned version's definition.
	api, defVersion, ok := lib.SelectTwoArgsRestfulAPI("demo", "CreateReport", "v2", true)
	require.True(t, ok)
	require.Equal(t, "v2", defVersion)
	require.Equal(t, "/v2/reports", api.PathPattern)

	// Pinned miss falls back to the RESTful default version's full definition.
	api, defVersion, ok = lib.SelectTwoArgsRestfulAPI("demo", "Legacy", "v2", true)
	require.True(t, ok)
	require.Equal(t, "v1", defVersion)
	require.Equal(t, "/v1/legacy", api.PathPattern)

	// A non-pinned call keeps the product-default lookup and never falls back.
	_, _, ok = lib.SelectTwoArgsRestfulAPI("demo", "Legacy", "v2", false)
	require.False(t, ok)

	// Both versions miss.
	_, _, ok = lib.SelectTwoArgsRestfulAPI("demo", "Ghost", "v2", true)
	require.False(t, ok)
}

func TestSelectTwoArgsRestfulAPIRejectsRPCDefaultFallback(t *testing.T) {
	canonical := newFakeCanonicalRepo()
	canonical.AddVersionIndex("demo", "v1", &canonicalmeta.VersionIndex{
		Style: "rpc", Version: "v1",
		APIs: map[string]canonicalmeta.VersionAPIEntry{"Legacy": {}},
	})
	canonical.AddVersionIndex("demo", "v2", &canonicalmeta.VersionIndex{
		Style: "restful", Version: "v2",
		APIs: map[string]canonicalmeta.VersionAPIEntry{"CreateReport": {}},
	})
	// The default v1 does define Legacy, but it is an RPC API with no ROA
	// method/path, so a pinned v2 miss must not borrow it for a restful call.
	canonical.AddAPI("demo", "v1", &canonicalmeta.API{Name: "Legacy"})

	builtin, err := meta.MockLoadRepository([]meta.Product{{
		Code: "demo", Version: "v1", ApiStyle: "rpc", ApiNames: []string{"Legacy"},
	}})
	require.NoError(t, err)
	lib := &Library{builtinRepo: builtin, canonicalRepo: canonical}

	_, _, ok := lib.SelectTwoArgsRestfulAPI("demo", "Legacy", "v2", true)
	require.False(t, ok)
}
