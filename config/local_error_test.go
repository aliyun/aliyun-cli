package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/stretchr/testify/require"
)

func localCode(err error) string {
	var coded interface{ LocalErrorCode() string }
	if errors.As(err, &coded) {
		return coded.LocalErrorCode()
	}
	return ""
}

func TestCodedErrorPreservesMessageAndChain(t *testing.T) {
	base := errors.New("root cause")
	err := withCode(codeProfileNotFound, base)

	require.Equal(t, "root cause", err.Error())
	require.True(t, errors.Is(err, base))
	require.Equal(t, codeProfileNotFound, localCode(err))
	require.Nil(t, withCode(codeProfileNotFound, nil))
}

func TestValidateAttachesReasonCodes(t *testing.T) {
	cases := []struct {
		name    string
		profile Profile
		want    string
	}{
		{"region-empty", Profile{Name: "p", Mode: AK, AccessKeyId: "a", AccessKeySecret: "s"}, codeProfileNotConfigured},
		{"mode-empty", Profile{Name: "p", RegionId: "cn-hangzhou"}, codeProfileNotConfigured},
		{"invalid-mode", Profile{Name: "p", RegionId: "cn-hangzhou", Mode: AuthenticateMode("Bogus")}, codeAuthModeInvalid},
		{"ak-missing-secret", Profile{Name: "p", RegionId: "cn-hangzhou", Mode: AK, AccessKeyId: "a"}, codeAuthFieldMissing},
		{"sts-missing-token", Profile{Name: "p", RegionId: "cn-hangzhou", Mode: StsToken, AccessKeyId: "a", AccessKeySecret: "s"}, codeAuthFieldMissing},
		{"ram-missing-arn", Profile{Name: "p", RegionId: "cn-hangzhou", Mode: RamRoleArn, AccessKeyId: "a", AccessKeySecret: "s"}, codeAuthFieldMissing},
	}
	for _, tc := range cases {
		p := tc.profile
		err := p.Validate()
		require.Error(t, err, tc.name)
		require.Equal(t, tc.want, localCode(err), tc.name)
	}
}

func TestConfigurationLoadErrorCodes(t *testing.T) {
	dir := t.TempDir()

	bad := filepath.Join(dir, "bad.json")
	require.NoError(t, os.WriteFile(bad, []byte("{not-json"), 0600))
	_, err := LoadOrCreateConfiguration(bad)
	require.Error(t, err)
	require.Equal(t, codeConfigParseFailed, localCode(err))

	_, err = LoadConfigurationFromFile(filepath.Join(dir, "missing.json"))
	require.Error(t, err)
	require.Equal(t, codeConfigReadFailed, localCode(err))

	require.Equal(t, codeProfileNotFound, localCode(newUnknownProfileError("nope", bad, NewConfiguration())))
}

func localErrorHelperCommand(mode string) string {
	return `"` + os.Args[0] + `" -test.run=^TestHelperProcess$ -- ` + mode
}

func TestHelperProcess(t *testing.T) {
	for i, arg := range os.Args {
		if arg != "--" || i+1 >= len(os.Args) {
			continue
		}
		switch os.Args[i+1] {
		case "exit-nonzero":
			os.Exit(3)
		case "invalid-json":
			_, _ = os.Stdout.WriteString("not-json")
			os.Exit(0)
		default:
			os.Exit(2)
		}
	}
}

func TestGetCredentialFetchReasonCodes(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "")
	t.Setenv(EnvDisableExternalProcess, "")

	failedProcess := Profile{Name: "p", RegionId: "cn-hangzhou", Mode: External, ProcessCommand: localErrorHelperCommand("exit-nonzero")}
	_, err := failedProcess.GetCredential(nil, nil)
	require.Error(t, err)
	require.Equal(t, codeCredentialFetchFailed, localCode(err))
	var exitErr *exec.ExitError
	require.True(t, errors.As(err, &exitErr), "expected *exec.ExitError, got %T", err)
	require.Equal(t, 3, exitErr.ExitCode())

	badOutput := Profile{Name: "p", RegionId: "cn-hangzhou", Mode: External, ProcessCommand: localErrorHelperCommand("invalid-json")}
	_, err = badOutput.GetCredential(nil, nil)
	require.Error(t, err)
	require.Equal(t, codeCredentialFetchFailed, localCode(err))
	var syntaxErr *json.SyntaxError
	require.True(t, errors.As(err, &syntaxErr), "expected *json.SyntaxError, got %T", err)
}

func TestConfigureCommandWrappersPreserveReasonCode(t *testing.T) {
	isolatedConfigurationLifecycle(t)
	ctx := cli.NewCommandContext(new(bytes.Buffer), new(bytes.Buffer))
	AddFlags(ctx.Flags())

	originLoad := hookLoadConfigurationWithContext
	originCreate := hookLoadOrCreateConfiguration
	defer func() {
		hookLoadConfigurationWithContext = originLoad
		hookLoadOrCreateConfiguration = originCreate
	}()

	coded := func() error { return withCode(codeConfigReadFailed, errors.New("read failed")) }
	hookLoadConfigurationWithContext = func(fn func(*cli.Context) (*Configuration, error)) func(*cli.Context) (*Configuration, error) {
		return func(*cli.Context) (*Configuration, error) { return nil, coded() }
	}
	hookLoadOrCreateConfiguration = func(fn func(string) (*Configuration, error)) func(string) (*Configuration, error) {
		return func(string) (*Configuration, error) { return nil, coded() }
	}

	cases := []struct {
		name string
		want string
		call func() error
	}{
		{"list", "load configure failed: read failed", func() error { return doConfigureList(ctx) }},
		{"delete", "ERROR: load configure failed: read failed", func() error { return doConfigureDelete(ctx, "x") }},
		{"switch", "load configuration failed read failed", func() error { return doConfigureSwitch(ctx) }},
		{"set", "load configuration failed read failed", func() error { return doConfigureSet(ctx) }},
	}
	for _, c := range cases {
		err := c.call()
		require.EqualError(t, err, c.want, c.name)
		require.Equal(t, codeConfigReadFailed, localCode(err), c.name)
	}
}
