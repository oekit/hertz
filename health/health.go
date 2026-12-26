// Package health 提供 Hertz 健康检查端点。
//
// 所有 enjoydream 后端服务共享此模块，提供 /ping、/health、/buildVersion 三个基础端点。
//
// 基本用法:
//
//	func customizedRegister(r *server.Hertz) {
//	    health.RegisterHealthRoutes(r)
//	}
//
// 自定义配置:
//
//	health.RegisterHealthRoutes(r,
//	    health.WithPingPath("/livez"),
//	    health.WithHealthPath("/readyz"),
//	    health.WithCheckers(
//	        health.NamedDBChecker("mysql", db),
//	        redischeck.NamedRedisChecker("redis", redisClient), // Redis 检查器在 health/redischeck
//	    ),
//	)
//
// 响应格式: 使用 ekit 统一响应格式 {code, data, message, trace_id}
//
// /health 的响应体可直接用导出的 health.HealthResponse 解码：
// data.status 是整体状态（health.StatusOK / StatusDegraded / StatusError），
// data.checks 是逐项结果数组（name/status/error）。
// 消费方不必手写信封结构体去猜内层形态——见 HealthResponse 的 godoc，
// 其中列出了消费方极易猜错的 4 点。
//
// 端点说明:
//   - /ping: 存活探针，仅返回 200，不做依赖检查（K8s liveness probe）
//   - /health: 就绪探针，检查所有注册的 Checker（K8s readiness probe）
//   - /buildVersion: 构建版本信息（经 versionh.Handler 注册）
//
// 任一路径传空字符串即跳过该路由注册（如只要 /ping 不要 /buildVersion：
// WithVersionPath("")）。
//
// 内置 Checker:
//   - DBChecker / NamedDBChecker: MySQL PING 检查（stdlib database/sql，本包）
//   - RedisChecker / NamedRedisChecker: Redis PING 检查
//     （在子包 github.com/oekit/hertz/health/redischeck，避免核心包拖入 go-redis）
//   - 自定义 Checker: 实现 HealthChecker 函数类型
//
// 软依赖降级: Checker 可返回 health.Degraded(err) 标记降级——
// CheckResult.Status = health.StatusDegraded、Error 填充，但 HTTP 仍 200（就绪不失败），
// data.status 可为 StatusDegraded 供告警识别，软依赖不可用不会误杀就绪。
//
// # 与 bootstrap/healthz 的规范与差异
//
// oekit 里有两个健康检查形态，职责分工不同：
//
//   - **hertz/health（本包）是 HTTP 服务的规范形态**：ekit 统一信封
//     {code,data,message,trace_id} + data.status 三态（ok/degraded/error，
//     软依赖降级不摘流），逐项明细 checks 数组，响应体可用导出的
//     HealthResponse 直接解码。
//   - **bootstrap/healthz 是传输无关的极简形态**：包级 registry +
//     Handle(ctx) 返回 (statusCode, jsonBody)，由业务的 HTTP handler 桥接
//     （c.Data 直写，勿 c.JSON 二次编码），不绑定 hertz——kitex 等非 HTTP
//     服务也能用。
//
// 差异速查（选型/对接时勿混淆两包的响应契约）：
//
//	响应形状    hertz/health: ekit 信封 {code,data,message,trace_id}，
//	            bootstrap/healthz: 裸对象 {status,closed,checks}
//	默认总超时  hertz/health: 3s（WithCheckTimeout 调整）
//	            bootstrap/healthz: 5s（SetCheckTimeout 调整）
//	超时文案    hertz/health: 单项 error 记 "timeout"
//	            bootstrap/healthz: 记 "check timeout after 5s"（含实际超时时长）
//
// 收割骨架已单源（第七轮审计 Lane3 条目6）：结果通道 + deadline 排空收割
// （#254）与总超时 cause 标记（#48）收编在 bootstrap/healthz（Harvest /
// ErrTotalTimeout），本包 harvestTimed 与 WithTimeoutCause 均为消费薄壳——
// 改收割/归因语义只改单源一处，但两仓 #254 回归须同时跑绿。上表的超时
// 文案差异是回调侧组装的刻意保留（响应契约不同），不在单源范围内。
//
// 选型：hertz HTTP 服务用本包（规范形态，含 Degraded 三态与脱敏策略）；
// 非 HTTP / 不想引入 hertz 依赖的进程级健康检查用 bootstrap/healthz。
// 两包的语义对齐（healthz 侧三态/降级支持的演进）以 bootstrap 仓文档为准，
// 本节仅钉住上表所列的既有差异。
// 生命周期: Experimental
package health

import (
	"context"
	"database/sql"
	"sync"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"github.com/oekit/bootstrap/healthz"
	"github.com/oekit/concurrency/async"
	"github.com/oekit/hertz/versionh"
	"github.com/oekit/logx"
	mw "github.com/oekit/middleware"
	"github.com/oekit/middleware/hmw"
	"github.com/oekit/pkg/errors"
)

// HealthChecker 健康检查函数类型。
// 返回 nil 表示检查通过；返回 error 表示检查失败；
// 返回 Degraded(err) 表示软依赖降级（HTTP 200，Status = StatusDegraded）。
type HealthChecker func(ctx context.Context) error

// CheckResult 单项检查结果。
//
// 是 HealthData.Checks 的元素类型，name/status/error 三字段与实际 JSON 逐字段对应：
//
//	{"name":"db","status":"ok"}
//	{"name":"mcp-tools","status":"degraded","error":"check degraded"}
//
// 注意单项详情在 error 字段，不在 message（message 是顶层信封消息）。
type CheckResult struct {
	Name   string `json:"name"`
	Status Status `json:"status"` // StatusOK / StatusDegraded / StatusError
	Error  string `json:"error,omitempty"`
}

// DegradedError 表示软依赖降级：不影响就绪（HTTP 200），但
// CheckResult.Status = StatusDegraded、Error 填充，供告警系统识别。
// 与硬失败（Status = StatusError → HTTP 503）区分：软依赖（缓存、旁路服务等）
// 不可用应保持可见，但不应让就绪探针失败导致实例被摘流。
//
// 本类型是 pkg/errors.DegradedError 的类型别名（#533 单源收敛）：
// 实现单源于 pkg/errors/degraded.go（语义逐字对齐，pkg 侧实现即从本包
// 这份收敛过去），Error() 的 nil-Err 回退 "degraded"、Unwrap 透传
// errors.Is/As 链等行为不变；类型别名保证 errors.As(*DegradedError)
// 判定与既有代码完全兼容，消费方代码无需改动。
type DegradedError = errors.DegradedError

// Degraded 将错误标记为软依赖降级（薄委托 pkg/errors.Degraded）。
// 在 Checker 中返回 health.Degraded(err)，/health 仍 200，
// 该项 CheckResult.Status = StatusDegraded（data.status = StatusDegraded 供告警）。
//
// 用法:
//
//	health.WithCheckers(health.NamedChecker("cache", func(ctx context.Context) error {
//	    if err := cache.Ping(ctx); err != nil {
//	        return health.Degraded(err) // 软依赖：降级但不摘流
//	    }
//	    return nil
//	}))
func Degraded(err error) error {
	return errors.Degraded(err)
}

// Checker 带名称的健康检查器。
type Checker struct {
	Name    string
	checker HealthChecker
}

// NamedChecker 为 Checker 添加名称，用于检查结果展示。
func NamedChecker(name string, checker HealthChecker) *Checker {
	return &Checker{Name: name, checker: checker}
}

func (n *Checker) check(ctx context.Context) error {
	return n.checker(ctx)
}

// safeCheck 调 [Checker.check] 并捕获 panic（健康检查不应让探针 goroutine
// 崩溃，checker panic 跳过结果投递会让 handler 的 <-ch 永久阻塞）。
// panic 值经 pkg/errors 收编（#182 单源）：defer RecoverTo(&err)() 习语与
// bootstrap/healthz.safeRun 逐字统一（第七轮审计 Lane3 条目6）——check 以
// panic(err) 失败时错误身份不丢（errors.Is/As 可穿透到原始 error），栈与
// 类型信息恒在场；文案由 PanicError 的 "panic: <类型>: <值>" 提供。
// 无 panic 时零包装开销。
func safeCheck(c *Checker, ctx context.Context) (err error) {
	defer errors.RecoverTo(&err)()
	return c.check(ctx)
}

// Options 配置选项
type Options struct {
	PingPath      string
	HealthPath    string
	VersionPath   string
	Checkers      []*Checker
	CheckTimeout  time.Duration
	VerboseErrors bool
}

// HealthOption 配置函数类型
type HealthOption func(*Options)

// WithPingPath 自定义 ping 路径，默认 /ping。
// 传空字符串跳过该路由注册。
func WithPingPath(path string) HealthOption {
	return func(o *Options) {
		o.PingPath = path
	}
}

// WithHealthPath 自定义 health 路径，默认 /health。
// 传空字符串跳过该路由注册。
func WithHealthPath(path string) HealthOption {
	return func(o *Options) {
		o.HealthPath = path
	}
}

// WithVersionPath 自定义 buildVersion 路径，默认 /buildVersion。
// 传空字符串跳过该路由注册。
func WithVersionPath(path string) HealthOption {
	return func(o *Options) {
		o.VersionPath = path
	}
}

// WithCheckers 注入自定义健康检查函数。
// nil 项会在构造 handler 时被过滤（忽略），避免禁用超时路径下
// nil Checker 访问 Name 触发 panic 导致结果缺失、/health 永久挂死。
func WithCheckers(checkers ...*Checker) HealthOption {
	return func(o *Options) {
		o.Checkers = append(o.Checkers, checkers...)
	}
}

// WithCheckTimeout 设置就绪检查的总超时（默认 3s）。
// 超时后立即以已完成的检查结果响应，未完成的检查标记为 timeout，
// 保证 /health 响应时间有上界——即使某个 checker 不感知 context 取消。
// 传 0 或负值禁用超时（仅在确信所有 checker 都能自行返回时使用）。
func WithCheckTimeout(d time.Duration) HealthOption {
	return func(o *Options) {
		o.CheckTimeout = d
	}
}

// WithVerboseErrors 开启错误详情暴露（默认关闭）。
//
// 默认（关闭）时 CheckResult.Error 脱敏为 "check failed" / "check degraded"，
// 避免内部连接串、凭据片段等经 /health 暴露给探针调用方。
// 开启后 CheckResult.Error 直接暴露 err.Error()，适合内网调试/开发环境。
// timeout 标记不受影响（本身就是脱敏文案）。
func WithVerboseErrors() HealthOption {
	return func(o *Options) {
		o.VerboseErrors = true
	}
}

// defaultCheckTimeout 是就绪检查的总超时默认值。
const defaultCheckTimeout = 3 * time.Second

// defaultOptions 返回默认配置
func defaultOptions() *Options {
	return &Options{
		PingPath:     "/ping",
		HealthPath:   "/health",
		VersionPath:  "/buildVersion",
		CheckTimeout: defaultCheckTimeout,
	}
}

// response 是 ekit 平台统一响应格式，字段与 middleware.Response 保持一致。
// 本包属于传输层端点，内联该结构以消除对 middleware 包的反向依赖（review L5），
// 响应体 JSON 形状不变：{"code":0,"data":...,"message":"...","trace_id":"..."}。
//
// 仅 /ping 使用（data 为 null）。/health 使用导出的 HealthResponse，
// 其 data 是强类型的 HealthData（status + checks）——消费方可直接解码，
// 不必手写信封结构体，见 response.go。
type response struct {
	Code    int    `json:"code"`     // 业务状态码：0=成功，非0=失败
	Data    any    `json:"data"`     // 业务数据，失败时为 null
	Message string `json:"message"`  // 描述信息
	TraceID string `json:"trace_id"` // 链路追踪 ID，贯穿请求日志，用于问题排查
}

// PingHandler 返回存活探针 handler。
// 仅返回 200 表示进程存活，不做任何依赖检查。
// 适用于 K8s liveness probe。
func PingHandler(ctx context.Context, c *app.RequestContext) {
	// 自写信封：显式标记跳过 ResponseMiddleware 包壳（middleware v0.34+
	// 已删除「顶层含 code 即跳过」的 JSON 嗅探，不标记会被二次包壳，#543）。
	mw.SkipResponseWrap(c)
	c.JSON(consts.StatusOK, response{
		Code: 0, Data: nil, Message: "pong", TraceID: hmw.FromRequestContext(c),
	})
}

// indexedResult 是单个检查的索引化结果：检查并发执行，
// 通过 channel 汇聚（而非共享 slice），保证 handler 超时返回后
// 迟到的 goroutine 仍能安全退出且不产生数据竞争。
type indexedResult struct {
	idx int
	res CheckResult
}

// harvestTimed 以硬截止收割检查结果——本函数是 bootstrap/healthz.Harvest
// （「结果通道 + deadline 收割」骨架单源，第七轮审计 Lane3 条目6 收编）的
// hertz 侧消费薄壳：select / 非阻塞排空 / 补记 timeout 的逻辑只存在单源
// 一份，本层只做 hertz 侧结果组装（indexedResult → results 数组按 idx
// 投递、超时补记 CheckResult{Name, StatusError, "timeout"}）。改收割语义
// 只改单源，但 hertz/health 与 bootstrap/healthz 两仓 #254 回归须同时跑绿。
//
// 单源契约摘要（详见 healthz.Harvest godoc）：deadline 到点先非阻塞排空
// 已在通道里的完成结果，再给仍未返回的 checker 补记 timeout——排空是必须
// 的，select 在 ch 与 deadline 同时就绪时按均匀伪随机选分支，抢到 deadline
// 分支不代表结果没到；直接补记会把已完成 check 的真实状态误杀成 "timeout"
// （成功 check 假摘流、同一份代码在不同调度下产出不确定的 readiness body）。
// ch 容量=len(checkers)，迟到发送不阻塞、不泄漏 goroutine。
// deadline 传 nil 表示无超时（收满为止），用于 checkTimeout<=0 路径。
func harvestTimed(checkers []*Checker, results []CheckResult, filled []bool, ch <-chan indexedResult, deadline <-chan time.Time) {
	healthz.Harvest(len(checkers), ch, deadline,
		func(r indexedResult) int {
			results[r.idx], filled[r.idx] = r.res, true
			return r.idx
		},
		func(i int) {
			results[i] = CheckResult{Name: checkers[i].Name, Status: StatusError, Error: "timeout"}
		},
	)
}

// checkResultStatus 判定单项检查结果状态与文案。
// 返回 (status, errorText)。errorText 按 verbose 决定脱敏或透出。
// timedOut 仅对硬失败生效：软依赖降级（DegradedError）语义优先，不改判为 timeout。
func checkResultStatus(err error, timedOut, verbose bool) (status Status, errText string) {
	if err == nil {
		return StatusOK, ""
	}
	var deg *DegradedError
	if errors.As(err, &deg) {
		if verbose {
			return StatusDegraded, deg.Error()
		}
		return StatusDegraded, "check degraded"
	}
	if timedOut {
		return StatusError, "timeout"
	}
	if verbose {
		return StatusError, err.Error()
	}
	return StatusError, "check failed"
}

// NewHealthHandler 创建就绪探针 handler。
// 并发执行所有注册的 Checker，结果按注册顺序稳定输出；
// 全部通过返回 200，任一硬失败返回 503，仅降级（无硬失败）返回 200
// 且 data.status = StatusDegraded。适用于 K8s readiness probe。
//
// 检查受 CheckTimeout 总超时约束（默认 3s，可用 WithCheckTimeout 调整）：
// 超时后立即以已完成的检查结果响应，未完成的标记为 timeout。
//
// 错误文案默认脱敏为 "check failed" / "check degraded"，
// WithVerboseErrors() 开启后暴露 err.Error()。
func NewHealthHandler(opts ...HealthOption) app.HandlerFunc {
	o := defaultOptions()
	for _, opt := range opts {
		opt(o)
	}
	// 过滤 nil Checker：nil 项访问 checker.Name 会 panic，而结果通道按
	// len(checkers) 收满（禁用超时路径 wg.Wait 后仍等结果），缺失投递会让
	// /health 永久挂死。构造期过滤是首选，运行时 goroutine 仍保证恰好投递一次。
	checkers := make([]*Checker, 0, len(o.Checkers))
	for _, checker := range o.Checkers {
		if checker != nil {
			checkers = append(checkers, checker)
		}
	}
	checkTimeout := o.CheckTimeout
	verbose := o.VerboseErrors

	return func(ctx context.Context, c *app.RequestContext) {
		runCtx := ctx
		if checkTimeout > 0 {
			var cancel context.CancelFunc
			// WithTimeoutCause（bootstrap#48 权威归因；cause 用单源
			// healthz.ErrTotalTimeout，第七轮审计 Lane3 条目6 收编——原两仓
			// 各持一份哨兵、文案不同）：「本次超时由我们掐断」的唯一凭据——
			// 请求 ctx 自带 deadline（K8s 探针超时砍连接是常态）先到期时，
			// runCtx.Err() 同样是 DeadlineExceeded，但 cause 不是
			// ErrTotalTimeout，不应把 checker 的真实失败改判成 "timeout"。
			runCtx, cancel = context.WithTimeoutCause(ctx, checkTimeout, healthz.ErrTotalTimeout)
			defer cancel()
		}

		results := make([]CheckResult, len(checkers))
		filled := make([]bool, len(checkers))
		ch := make(chan indexedResult, len(checkers)) // 容量=len：迟到发送永不阻塞

		var wg sync.WaitGroup
		for i, checker := range checkers {
			wg.Add(1)
			async.GoSafe(func() {
				defer wg.Done()
				var res CheckResult
				sent := false
				// 最后防线：无论 goroutine 在哪个位置 panic（包括 checker.Name
				// 访问前），都保证恰好投递一次结果，避免收割端永久等待。
				defer func() {
					if !sent {
						res.Status, res.Error = StatusError, "check failed"
						ch <- indexedResult{idx: i, res: res}
					}
				}()
				res.Name = checker.Name
				// 每个 checker 单独派生 ctx（#171）：超时与否要看**该 checker
				// 是否真被总超时截断**（DeadlineExceeded），不能用共享 runCtx
				// 的取消状态推断——探针客户端提前断连（K8s 探针超时砍连接是
				// 常态）取消的是请求 ctx（Canceled），此刻恰好因真实故障失败的
				// checker 会被误标 "timeout"，verbose 文案与告警分诊全指向超时；
				// 父 ctx 取消时 checkerCtx 只携带 Canceled，原始 err 文案保留。
				checkerCtx, cancelChecker := context.WithCancel(runCtx)
				defer cancelChecker()
				// checker panic 就地收编为 error 结果（safeCheck，#182 单源）：
				// checkTimeout<=0 路径依赖"每个 checker 恰好投递一次"，panic
				// 跳过投递会让下面的 <-ch 永久阻塞（/health 挂死）。
				err := safeCheck(checker, checkerCtx)
				// timedOut 判据带 cause 核验（bootstrap#48 移植）：只有被
				// 本 handler 的总超时掐断（checkerCtx 自身无独立 deadline，
				// DeadlineExceeded 只能来自 runCtx）才改判 "timeout" 文案；
				// checker 内部依赖（DB 等）自己抛的 DeadlineExceeded 原样上报。
				// 同时要求 err 本身是 DeadlineExceeded（#556）：checker 在
				// deadline 之后、harvest 排空窗口内带着自己的真实失败返回时，
				// 结果已如实收录，不能再按 ctx 状态改判成 "timeout" 吞掉真实
				// 文案——已完成 check 的真实结果必须保留（与 harvest 排空契约一致）。
				timedOut := err != nil && errors.Is(err, context.DeadlineExceeded) &&
					checkerCtx.Err() == context.DeadlineExceeded &&
					errors.Is(context.Cause(runCtx), healthz.ErrTotalTimeout)
				status, errText := checkResultStatus(err, timedOut, verbose)
				res.Status, res.Error = status, errText
				if err != nil && status == StatusError {
					logx.CtxError(runCtx, "health check failed", logx.ErrKey, err)
				} else if err != nil {
					logx.CtxWarn(runCtx, "health check degraded", logx.ErrKey, err)
				}
				ch <- indexedResult{idx: i, res: res}
				sent = true
			})
		}

		// 收集结果（两条路径都经 harvestTimed → 单源 healthz.Harvest）。
		// 禁用超时（checkTimeout<=0）时等全部检查退出后以 nil deadline
		// 收满；启用超时则以硬截止收割——即使 checker 不感知 context
		// 取消，/health 的响应时间也有上界。
		var timer *time.Timer
		if checkTimeout <= 0 {
			wg.Wait()
			harvestTimed(checkers, results, filled, ch, nil)
		} else {
			timer = time.NewTimer(checkTimeout + 100*time.Millisecond)
			defer timer.Stop()
			harvestTimed(checkers, results, filled, ch, timer.C)
		}
		// 汇总：任一 error → 失败（503）；仅 degraded → 200 且 status=degraded；
		// 全 ok → 200。degraded 是软依赖降级，就绪不失败，但保持可见供告警。
		status := StatusOK
		for i := range results {
			switch results[i].Status {
			case StatusError:
				status = StatusError
			case StatusDegraded:
				if status == StatusOK {
					status = StatusDegraded
				}
			}
		}

		// 直接用导出的 HealthResponse 写响应：导出面即响应面，
		// 消费方解码 health.HealthResponse 拿到的是同一份结构（见 response.go）。
		data := HealthData{
			Checks: results,
			Status: status,
		}

		// 自写信封：显式标记跳过 ResponseMiddleware 包壳（#543）。
		mw.SkipResponseWrap(c)
		if status != StatusError {
			// ok 与 degraded 都保持就绪（HTTP 200）；degraded 时 data.status
			// 供告警系统识别软依赖问题，不触发摘流。
			msg := "success"
			if status == StatusDegraded {
				msg = "service degraded"
			}
			c.JSON(consts.StatusOK, HealthResponse{
				Code: 0, Data: data, Message: msg, TraceID: hmw.FromRequestContext(c),
			})
		} else {
			c.JSON(consts.StatusServiceUnavailable, HealthResponse{
				Code: 503, Data: data, Message: "service unhealthy", TraceID: hmw.FromRequestContext(c),
			})
			c.Abort()
		}
	}
}

// RegisterHealthRoutes 注册健康检查路由：/ping、/health、/buildVersion。
//
// 任一路径传空字符串即跳过对应路由注册（三个端点相互独立）：
//
//	// 只注册 /ping，不要 /health 和 /buildVersion
//	health.RegisterHealthRoutes(r, health.WithHealthPath(""), health.WithVersionPath(""))
//
// /buildVersion 经 versionh.Handler 直接注册（版本信息端点的唯一实现）。
func RegisterHealthRoutes(r *server.Hertz, opts ...HealthOption) {
	o := defaultOptions()
	for _, opt := range opts {
		opt(o)
	}

	if o.PingPath != "" {
		r.GET(o.PingPath, PingHandler)
	}
	if o.HealthPath != "" {
		r.GET(o.HealthPath, NewHealthHandler(opts...))
	}
	if o.VersionPath != "" {
		r.GET(o.VersionPath, versionh.Handler)
	}
}

// ==================== 内置 Checker ====================

// NamedDBChecker 创建带名称的 MySQL 健康检查函数。
func NamedDBChecker(name string, db *sql.DB) *Checker {
	return NamedChecker(name, func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, 1*time.Second)
		defer cancel()
		return db.PingContext(ctx)
	})
}

// DBChecker 创建 MySQL 健康检查函数（默认名称 "mysql"）。
func DBChecker(db *sql.DB) *Checker {
	return NamedDBChecker("mysql", db)
}
