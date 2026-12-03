package cliext

import (
	"github.com/aliyun/aliyun-cli/v3/cliext/acrutil"
	"github.com/aliyun/aliyun-cli/v3/cliext/agentbay"
	"github.com/aliyun/aliyun-cli/v3/cliext/appmanagerutil"
	"github.com/aliyun/aliyun-cli/v3/cliext/bl"
	"github.com/aliyun/aliyun-cli/v3/cliext/cms2"
	"github.com/aliyun/aliyun-cli/v3/cliext/computenestutil"
	"github.com/aliyun/aliyun-cli/v3/cliext/dgate"
	"github.com/aliyun/aliyun-cli/v3/cliext/ecctl"
	"github.com/aliyun/aliyun-cli/v3/cliext/esacli"
	"github.com/aliyun/aliyun-cli/v3/cliext/extension"
	"github.com/aliyun/aliyun-cli/v3/cliext/flowcli"
	"github.com/aliyun/aliyun-cli/v3/cliext/iact3"
	"github.com/aliyun/aliyun-cli/v3/cliext/kmscli"
	"github.com/aliyun/aliyun-cli/v3/cliext/lindormcli"
	"github.com/aliyun/aliyun-cli/v3/cliext/maxc"
	"github.com/aliyun/aliyun-cli/v3/cliext/mseutil"
	"github.com/aliyun/aliyun-cli/v3/cliext/ossutil"
	"github.com/aliyun/aliyun-cli/v3/cliext/otsutil"
	"github.com/aliyun/aliyun-cli/v3/cliext/rostran"
	"github.com/aliyun/aliyun-cli/v3/cliext/saectl"
	"github.com/aliyun/aliyun-cli/v3/cliext/sparksubmit"
)

// ExtensionSpecs returns the read-only update-check descriptors of every
// host-managed cliext extension. codeup-cli is intentionally absent: it has no
// managed download or version-check path.
func ExtensionSpecs() []extension.Spec {
	specs := []extension.Spec{
		agentbay.Spec(),
		appmanagerutil.Spec(),
		bl.Spec(),
		cms2.Spec(),
		computenestutil.Spec(),
		dgate.Spec(),
		ecctl.Spec(),
		esacli.Spec(),
		flowcli.Spec(),
		iact3.Spec(),
		kmscli.Spec(),
		lindormcli.Spec(),
		maxc.Spec(),
		mseutil.Spec(),
		ossutil.Spec(),
		otsutil.Spec(),
		rostran.Spec(),
		saectl.Spec(),
		sparksubmit.Spec(),
	}
	specs = append(specs, acrutil.Specs()...)
	return specs
}
