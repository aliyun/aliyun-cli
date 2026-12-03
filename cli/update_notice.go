package cli

import (
	"fmt"
	"io"

	"github.com/aliyun/aliyun-cli/v3/i18n"
)

// UpdateNotice is an additive diagnostic in the v1 error envelope. It does not
// replace the original error, recovery command, or exit status.
type UpdateNotice struct {
	Component string `json:"component"`
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Severity  string `json:"severity"`
	Command   string `json:"command"`
	Message   string `json:"message"`
}

// SetUpdateNoticeProvider binds a cache-only provider. The returned completion
// callback records reminders only after they were successfully rendered.
func (ctx *Context) SetUpdateNoticeProvider(fn func() ([]UpdateNotice, func(bool))) {
	ctx.updateNoticeProvider = fn
}

func (ctx *Context) SetUpdateOwner(kind, name string) {
	ctx.updateOwnerKind, ctx.updateOwnerName = kind, name
}
func (ctx *Context) UpdateOwner() (string, string) { return ctx.updateOwnerKind, ctx.updateOwnerName }

func (ctx *Context) takeUpdateNotices() (notices []UpdateNotice, complete func(bool)) {
	complete = func(bool) {}
	// Automatic diagnostics must never turn a business error into a panic.
	defer func() {
		if recover() != nil {
			notices = nil
			complete = func(bool) {}
		}
	}()
	notices = append(notices, ctx.compatibilityNotices...)
	ctx.compatibilityNotices = nil
	if ctx.updateNoticeProvider != nil {
		remote, done := ctx.updateNoticeProvider()
		return append(notices, remote...), done
	}
	return
}

func (ctx *Context) AddCompatibilityNotice(notice UpdateNotice) {
	if ctx == nil {
		return
	}
	for _, n := range ctx.compatibilityNotices {
		if n.Component == notice.Component && n.Latest == notice.Latest {
			return
		}
	}
	ctx.compatibilityNotices = append(ctx.compatibilityNotices, notice)
}

// RenderUpdateNoticesTextOnly renders cached notices only when the connected
// output is human-readable text. Agent/structured modes keep their stream
// untouched so a single JSON envelope stays parseable.
func (ctx *Context) RenderUpdateNoticesTextOnly(w io.Writer) {
	if ctx == nil || w == nil || ctx.IsAgent() {
		return
	}
	ctx.RenderUpdateNotices(w)
}

// RenderUpdateNotices writes pending update notices in text form to w. Use it
// on error paths that print their own message and exit directly, bypassing
// processError. Only the cached notices are rendered: generating them never
// performs a network call.
func (ctx *Context) RenderUpdateNotices(w io.Writer) {
	if ctx == nil || w == nil {
		return
	}
	notices, complete := ctx.takeUpdateNotices()
	rendered := true
	for _, notice := range notices {
		label := i18n.T("Update available", "更新提示").Text()
		if notice.Severity == "compatibility" {
			label = i18n.T("Compatibility warning", "兼容性警告").Text()
		}
		if _, err := fmt.Fprintf(w, "\n[%s] %s\n", label, notice.Message); err != nil {
			rendered = false
		}
	}
	complete(rendered)
}
