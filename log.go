package hertz

import (
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/oekit/logx"
)

// hlogAdapter 将 ekit logx.Logger 适配为 Hertz hlog.FullLogger。
//
// 映射关系（21 方法 + SetOutput 单源在 logx.BridgeCore，logx#256 收编——
// 本类型只剩 hlog.Level 五档 SetLevel switch 与接口断言；注释所指
// kitex/log.go kclogAdapter 已迁 kitexlog 包，本行原为搬迁前路径注释，
// 已随本波勘误）：
//   - Trace → Debug（logx 无 Trace 级别）
//   - Notice → Info（logx 无 Notice 级别）
//   - Fatal → Error（ekit 不做 os.Exit）
//   - Ctx* 方法 → logx.Ctx* 方法（自动提取 trace_id）
type hlogAdapter struct {
	*logx.BridgeCore
}

var _ hlog.FullLogger = (*hlogAdapter)(nil)

// NewLogger 将 ekit [logx.Logger] 适配为 Hertz [hlog.FullLogger]。
//
// 调用后 Hertz 框架内部日志（网络层、连接异常、路由警告等）将通过 logx 输出，
// 自动携带 trace_id、service name 和结构化字段。
// 本函数会把自身所在文件注册为 logx 内部帧（logx.SkipCallerFiles），
// 使经由适配器的框架日志 caller 归属真实调用方；副作用仅此一项。
//
// 使用方式：
//
//	hlog.SetLogger(hertz.NewLogger(logx.NewSlogLogger("my-http")))
//
// ⚠️ 按判据（而非函数名）：**传入 `logx.IsHlogBacked(l) == true` 的 Logger
// 会形成 adapter → logx → hlog → adapter 的无限递归**（栈溢出 + 进程挂死），
// 本函数检测到即 panic 兜底（fail-fast，panic message 带实测值）。
// 常见触发路径：先 `hlog.SetLogger(...)` 改变了全局默认背端，随后
// `logx.Default()` / `logx.WithService(...)` 取到的就是 hlog-backed 实例——
// 默认背端未被改动时它们并非 hlog-backed，可以安全传入。
// 安全做法：`logx.IsHlogBacked(l)` 为 false 即可，或直接传
// `logx.NewStdLogger(...)` / `logx.NewSlogLogger(...)`。
func NewLogger(logger logx.Logger) hlog.FullLogger {
	if logger == nil {
		panic("hertz.NewLogger: logger must not be nil")
	}
	if logx.IsHlogBacked(logger) {
		panic("hertz.NewLogger: hlog-backed Logger causes infinite recursion " +
			"(IsHlogBacked=true) — 常见原因：先 hlog.SetLogger 改了全局默认背端，" +
			"再经 logx.Default()/WithService 取到 hlog-backed 实例；" +
			"use logx.NewSlogLogger(\"svc\") / logx.NewStdLogger(\"svc\") instead")
	}
	// caller 归属：21 个映射方法现居 logx.BridgeCore（bridge.go），其文件经
	// NewBridgeCore 自注册为 logx 内部帧（SkipCallerFiles），本文件不再注册。
	return &hlogAdapter{BridgeCore: logx.NewBridgeCore(logger)}
}

// SetLevel 按五档 switch 把 hlog.Level 映射到 logx.Level（枚举异构，
// 本侧独有；档位切分与方法级映射一致：Notice → Info）。实现经
// BridgeCore.SetLogLevel（logx#256 单源），21 个映射方法体已随
// logx.BridgeCore 收编（此前与 logx/kitexlog kclogAdapter 逐字双生
// ~90 行 × 2），本文件只剩 SetLevel switch 与接口断言。
func (a *hlogAdapter) SetLevel(lv hlog.Level) {
	switch {
	case lv <= hlog.LevelDebug:
		a.SetLogLevel(logx.LevelDebug)
	case lv <= hlog.LevelInfo:
		a.SetLogLevel(logx.LevelInfo)
	case lv <= hlog.LevelNotice:
		// 与方法级映射一致：Notice → Info（CtxNoticef → CtxInfof）
		a.SetLogLevel(logx.LevelInfo)
	case lv <= hlog.LevelWarn:
		a.SetLogLevel(logx.LevelWarn)
	default:
		a.SetLogLevel(logx.LevelError)
	}
}
