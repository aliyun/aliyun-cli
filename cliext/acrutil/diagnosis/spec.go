package diagnosis

import (
	"github.com/aliyun/aliyun-cli/v3/cliext/acrutil/binmgr"
	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
)

// Spec describes acr-diagnosis for the shared background update check.
func Spec() extension.Spec {
	return binmgr.Spec(diagnosisConfig, "acrutil", "aliyun extension update --name acrutil")
}
