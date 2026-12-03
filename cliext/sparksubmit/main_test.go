package sparksubmit

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/aliyun/aliyun-cli/v3/config"
	"github.com/stretchr/testify/require"
)

func TestNewSparkSubmitCommand_HelpOutput(t *testing.T) {
	stdout := &bytes.Buffer{}
	ctx := cli.NewCommandContext(stdout, &bytes.Buffer{})
	cmd := NewSparkSubmitCommand()
	ctx.EnterCommand(cmd)

	if err := cmd.Help(ctx, nil); err != nil {
		t.Fatal(err)
	}
	out := stdout.String()
	for _, want := range []string{"spark-submit", EnvExecPath, EnvWorkspaceID, "Java"} {
		if !strings.Contains(out, want) {
			t.Fatalf("help output missing %q:\n%s", want, out)
		}
	}
}

func TestNewSparkSubmitCommandSuppressesExitError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("spark-submit is not supported on Windows")
	}
	c, _, stderr := sparkLifecycleContext(t)
	previousLook, previousProfile, previousCommand := lookPathFunc, loadProfileFunc, execCommandFunc
	t.Cleanup(func() {
		lookPathFunc, loadProfileFunc, execCommandFunc = previousLook, previousProfile, previousCommand
	})
	lookPathFunc = func(string) (string, error) { return filepath.Join(c.configPath, "java"), nil }
	loadProfileFunc = func(*cli.Context) (config.Profile, error) {
		return config.Profile{Mode: config.StsToken, AccessKeyId: "id", AccessKeySecret: "secret", StsToken: "token", RegionId: "cn-hangzhou"}, nil
	}
	require.NoError(t, os.MkdirAll(filepath.Dir(c.execFilePath), 0755))
	require.NoError(t, os.WriteFile(c.execFilePath, []byte("cached tool"), 0755))
	t.Setenv(EnvNoUpdateCheck, "1")
	t.Setenv(EnvWorkspaceID, "workspace")
	t.Setenv("ALIYUN_CLI_TEST_SPARK_PROCESS", "failure")
	execCommandFunc = func(string, ...string) *exec.Cmd {
		return exec.Command(os.Args[0], "-test.run=^TestSparkSubmitExecutionChild$", "--")
	}
	presented := 0
	c.originCtx.SetUpdateNoticeProvider(func() ([]cli.UpdateNotice, func(bool)) {
		presented++
		return []cli.UpdateNotice{{Severity: "update", Message: "update spark-submit"}}, func(bool) {}
	})
	cli.DisableExitCode()
	t.Cleanup(cli.EnableExitCode)

	require.NoError(t, NewSparkSubmitCommand().Run(c.originCtx, []string{"--kill", "job-1"}))
	require.Equal(t, 1, presented, "the extension notice must be rendered before the direct exit")
	require.Contains(t, stderr.String(), "update spark-submit")
}
