package openapi

import (
	"testing"

	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/stretchr/testify/require"
)

// A --force call for a product with no canonical metadata must not report
// ms=b: the invoker never uses bundled API metadata for that request.
func TestForceUnknownProductHasNoMetadataSource(t *testing.T) {
	c, ctx, _, _ := newCanonicalHelpTestContext(t)
	c.profile = config.Profile{Mode: config.AK, AccessKeyId: "id", AccessKeySecret: "secret", RegionId: "cn-hangzhou"}
	config.AddFlags(ctx.Flags())
	config.SkipSecureVerify(ctx.Flags()).SetAssigned(true)
	ForceFlag(ctx.Flags()).SetAssigned(true)
	VersionFlag(ctx.Flags()).SetAssigned(true)
	VersionFlag(ctx.Flags()).SetValue("2020-01-01")
	config.EndpointFlag(ctx.Flags()).SetAssigned(true)
	config.EndpointFlag(ctx.Flags()).SetValue("unknown.cn-hangzhou.aliyuncs.com")

	invoker, err := c.createInvoker(ctx, "unknown-product", "SomeAction", "")
	require.NoError(t, err)
	force, ok := invoker.(*ForceRpcInvoker)
	require.True(t, ok, "unknown product without RESTful method falls back to ForceRpcInvoker")
	require.Empty(t, force.BasicInvoker.uaOptions.MetadataSource)
}
