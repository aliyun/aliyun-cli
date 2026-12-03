package acrutil

import (
	"bytes"
	"errors"
	"testing"

	"github.com/aliyun/aliyun-cli/v3/cli"
	"github.com/stretchr/testify/require"
)

func TestUpgradeRefreshesBothManagedBinaries(t *testing.T) {
	originalSkill, originalDiagnosis := skillUpgradeFn, diagnosisUpgradeFn
	t.Cleanup(func() { skillUpgradeFn, diagnosisUpgradeFn = originalSkill, originalDiagnosis })

	var order []string
	skillUpgradeFn = func(*cli.Context) error { order = append(order, "skill"); return nil }
	diagnosisUpgradeFn = func(*cli.Context) error { order = append(order, "diagnosis"); return nil }

	var out, errOut bytes.Buffer
	require.NoError(t, Upgrade(cli.NewCommandContext(&out, &errOut)))
	require.Equal(t, []string{"skill", "diagnosis"}, order)
}

func TestUpgradeStopsWhenFirstBinaryFails(t *testing.T) {
	originalSkill, originalDiagnosis := skillUpgradeFn, diagnosisUpgradeFn
	t.Cleanup(func() { skillUpgradeFn, diagnosisUpgradeFn = originalSkill, originalDiagnosis })

	diagnosisCalled := false
	skillUpgradeFn = func(*cli.Context) error { return errors.New("acr-skill download failed") }
	diagnosisUpgradeFn = func(*cli.Context) error { diagnosisCalled = true; return nil }

	var out, errOut bytes.Buffer
	require.ErrorContains(t, Upgrade(cli.NewCommandContext(&out, &errOut)), "acr-skill download failed")
	require.False(t, diagnosisCalled, "the second binary must not be touched after the first failure")
}
