package acrutil

import (
	"github.com/aliyun/aliyun-cli/v3/cliext/acrutil/diagnosis"
	"github.com/aliyun/aliyun-cli/v3/cliext/acrutil/skill"
	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
)

// Specs describes both managed binaries of `aliyun acrutil` for the shared
// background update check.
func Specs() []extension.Spec {
	return []extension.Spec{skill.Spec(), diagnosis.Spec()}
}
