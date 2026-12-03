package diagnosis

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSpecDescribesManagedDiagnosisBinary(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	spec := Spec()
	require.Equal(t, diagnosisConfig.Name, spec.Name)
	require.Equal(t, "acrutil", spec.Owner)
	require.Equal(t, "aliyun extension update --name acrutil", spec.Command)
	version, managed, available := spec.Installed(context.Background())
	require.Empty(t, version)
	require.True(t, managed)
	require.False(t, available)
	require.NotNil(t, spec.Latest)
}
