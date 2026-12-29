// Package govhertz 把 gov.Store 消费成 hertz server 治理中间件
// (audit 5.2 阶段 1:hertz 侧治理)。kitex 侧继续用既有 NewGovernanceConfig,
// 阶段 2 迁移到同一份模板。
//
// 用法(bootstrap.Run 内):
//
//	store := gov.NewStore(nil)
//	// Nacos 监听回调里:cfg, _ := gov.Parse(data); store.Update(cfg)
//	h.Use(govhertz.NewLimiterMiddleware(store))  // 超限 429
//	h.Use(govhertz.NewTimeoutMiddleware(store))  // 注入 per-request deadline
//
// 生命周期: Experimental
package govhertz

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/cloudwego/hertz/pkg/app"

	gov "github.com/oekit/core/governance"
	mw "github.com/oekit/middleware"
)

// routePath 返回用于治理策略匹配的路径:优先取**路由模板**
// (如 "/order/:id"),未匹配到路由时回退原始请求路径。
//
// 此前用原始路径匹配:带路径参数的路由("/order/123")永远命中不了
// path 级策略(策略键是模板形态),只落到全局键 ⇒ 参数化路由的治理策略
// 形同虚设。静态路由的模板与原始路径一致,行为不变。
func routePath(c *app.RequestContext) string {
	if p := c.FullPath(); p != "" {
		return p
	}
	return string(c.Path())
}

// bucket 是极简令牌桶:策略热更只原地换 policy 参数(以配置代际单向推进,
// 见 applySnapshot),桶态(tokens/last)始终保留——清零重置等价突发放行
// (策略 flap 窗口内桶被反复清零,#169)。tokens 超出新 burst 由 allow 的
// 上限钳制自然收敛,不需要重建。
type bucket struct {
	gen    int64 // 已生效策略的配置代际(store 版本,单调递增)
	policy gov.LimiterPolicy
	mu     sync.Mutex
	tokens float64
	last   time.Time
}

// bucketCapacity 返回策略的桶容量（core LimiterPolicy 口径）：Burst，0 时
// 取 Rate。桶的初始令牌数（[newBucket]）与上限钳制（allow）必须同一来源——
// 两套口径会让突发上限实际不生效（#234）。
func bucketCapacity(pol gov.LimiterPolicy) int {
	if pol.Burst > 0 {
		return pol.Burst
	}
	return pol.Rate
}

// allow 消费一个令牌;被拒时返回下一个可用令牌的建议等待时长(Retry-After
// 口径,#343):按当前速率补到 1 个令牌需 (1-tokens)/rate 秒。等待时长与
// 放行判定在同一把锁内、同一份桶态上结算——锁外二次读桶态与并发消费构成
// 竞态。被拒请求不消耗令牌,与 concurrency TokenBucket.RetryAfter 的
// 「探测不消耗配额」语义一致。
func (b *bucket) allow(now time.Time) (bool, time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	burst := bucketCapacity(b.policy)
	elapsed := now.Sub(b.last).Seconds()
	b.last = now
	b.tokens += elapsed * float64(b.policy.Rate)
	if b.tokens > float64(burst) {
		b.tokens = float64(burst)
	}
	if b.tokens < 1 {
		// Rate>0 由 gov.Parse→Validate 保证(limiter.rate must be > 0);
		// 0 值防御性回退为不给出等待时长(0 经 setRateLimitRejectHeaders 的
		// 下限钳制仍回 Retry-After: 1)。
		if b.policy.Rate <= 0 {
			return false, 0
		}
		wait := time.Duration(float64(time.Second) * (1 - b.tokens) / float64(b.policy.Rate))
		return false, wait
	}
	b.tokens--
	return true, 0
}

// newBucket 构造新桶：初始令牌数 = 桶容量（#234）。此前写死 pol.Rate——
// 容量口径在 allow 里按 Burst 钳制、存量口径却是 Rate，两套口径并存：
// 运维按「平时 1 QPS、允许 100 突发」配 rate=1 burst=100，实际首个突发只
// 放行 1 个，其余全 429，突发上限在新桶上不生效。初始存量改用与容量同一
// 来源的 [bucketCapacity]（Burst，0 时取 Rate），与令牌桶模型的标准语义
// （新桶满）一致。
func newBucket(gen int64, pol gov.LimiterPolicy, now time.Time) *bucket {
	return &bucket{gen: gen, policy: pol, tokens: float64(bucketCapacity(pol)), last: now}
}

// applySnapshot 把一份配置快照(带其发布代际 gen)合并进桶:只有**新于**
// 桶代际的快照才允许改写策略,且只换 policy 参数、不动 tokens/last。
//
// 为什么按代际单向推进(#169):热更窗口内并发请求各自 LoadVersion,快照
// 新旧不一——旧快照(P1)若按值比较改写桶,会把已收敛到 P2 的桶整桶回退,
// 并把 tokens 清零重置成 P1.Rate;flap 窗口内反复发生等价一次突发放行。
// 改为「代际大者为准」后旧快照按桶内现策略执行;新快照改写时保留桶态,
// 已消耗的配额不因配置切换被凭空补满。
func applySnapshot(b *bucket, pol gov.LimiterPolicy, gen int64) {
	// 代际比较与策略替换必须整体持锁:allow 在锁内读 policy,锁外读写构成 data race
	b.mu.Lock()
	if gen > b.gen {
		b.gen = gen
		b.policy = pol
	}
	b.mu.Unlock()
}

// NewLimiterMiddleware 返回动态限流中间件:按 "METHOD:path" → "path" → ""
// 从 Store 取 LimiterPolicy,超限拒绝(#343:429 + Retry-After/X-RateLimit-Reset
// 响应头 + mw.ErrorResp 统一 JSON 信封,口径对齐 mw.RateLimitMiddleware 的
// 拒绝响应面——此前裸 429 空体、无 Retry-After,是同进程三轨拒绝响应面里
// 最裸的一轨)。策略变化按配置代际单向原地生效(旧快照不回退、不清桶态,
// 见 [applySnapshot])。
//
// store 必须非 nil:构造期 fail-fast(#291,与 nns.NewInstanceWatcher /
// registry.NewRegistry 同口径)——nil 会把解引用推迟到首个请求才 panic
// (裸 "nil pointer dereference",不指向「store 传错了」,且故障面从启动期
// 挪到请求期)。
//
// 路径取**路由模板**(见 [routePath])。
//
// 桶按**命中的配置键**分片(而非原始请求路径):精确策略 "POST:/order" 仍按
// path 独立计数;前缀/全局策略下同组 path 共享一个桶(高基数 path 不会撑爆
// 桶表,且聚合容量与配置语义一致)。
func NewLimiterMiddleware(store *gov.Store) app.HandlerFunc {
	if store == nil {
		panic("hertz/governance: NewLimiterMiddleware requires non-nil gov.Store")
	}
	var buckets sync.Map // 命中的配置键 → *bucket
	return func(ctx context.Context, c *app.RequestContext) {
		// LoadVersion 一次拿到一致的(配置, 代际)对:代际要与快照同源,
		// Load()+Version() 两次调用可能拿到「新值配旧代次」的自相矛盾对
		cfg, gen := store.LoadVersion()
		pol, key, ok := cfg.LookupLimiterKey(string(c.Method()), routePath(c))
		if !ok {
			c.Next(ctx)
			return
		}
		now := time.Now()
		// 双查模式（#223）：LoadOrStore 的 newBucket 参数无论命中与否都会求值，
		// 命中路径上每请求白分配一个含锁的 bucket（纯热路径垃圾）。先 Load
		// 命中直接用；miss 分支才构造并 LoadOrStore——并发冷启动下的双插由
		// LoadOrStore 的原子性兜住，输者只是丢弃新桶，分配收敛到冷启动/新键。
		v, ok := buckets.Load(key)
		if !ok {
			v, _ = buckets.LoadOrStore(key, newBucket(gen, pol, now))
		}
		b := v.(*bucket)
		applySnapshot(b, pol, gen)
		if ok, wait := b.allow(now); !ok {
			// #343:拒绝响应对齐 mw.RateLimitMiddleware 的口径(middleware
			// ratelimit.go 拒绝路径)——先写 Retry-After/X-RateLimit-Reset
			// (等待时长由 [bucket.allow] 的桶态直接推出),再走 mw.ErrorResp
			// 统一 JSON 信封(与 mw 默认拒绝路径同一出口:HTTP 对齐码直复用、
			// trace_id 经 hmw.FromRequestContext 提取、写完 Abort)。govhertz
			// 是并发治理薄适配层,复用 mw.ErrorResp 而非本地再造信封同构体:
			// 同进程统一响应面只此一套,StatusMapper/信封字段变化不会漂移。
			mw.SetRateLimitRejectHeaders(c, wait) // middleware#347 导出面（本包逐字副本退役）
			mw.ErrorResp(c, http.StatusTooManyRequests, "too many requests")
			return
		}
		c.Next(ctx)
	}
}

// setRateLimitRejectHeaders 已退役（hertz#412，2026-11-30 深挖审计）：
// middleware#347 导出 SetRateLimitRejectHeaders 后，本包逐字副本（sim 1.00
// 实锤）与两个常量删除，拒绝路径直调 mw.SetRateLimitRejectHeaders。

// NewTimeoutMiddleware 返回动态超时中间件:按 "METHOD:path" → "path" →
// path 前缀最长匹配(按「/」段边界) → "" 从 Store 取超时(毫秒),给下游
// handler 的 ctx 注入 deadline(ctx 感知的依赖会提前中止)。到期由下游 ctx
// 传播体现,本中间件不主动掐断响应。
//
// 键形态与限流侧([NewLimiterMiddleware] → LookupLimiterKey)一致(#233):
// 此前复用面向 kitex 的 LookupTimeout(path, "")——第一档查的是
// path+":"(永远不是 "METHOD:path"),共享模板文档化的 {"GET:/slow":50}
// 在 hertz 侧静默失效;其「.」段前缀档是 service 名语义,套到路径上还会把
// /api 误命中到 /api.v1/users。
//
// 路径取**路由模板**(见 [routePath])。
//
// ⚠️ #235:deadline 到期前**不得**取消 ctx——cancel 不在中间件返回时调用
// (hertz 允许异步 handler 把工作交给后台 goroutine 后立即返回,中间件返回
// 即 defer cancel() 会把超时值变成 0ms)。子 ctx 由 WithTimeout 的内部定时器
// 在 deadline 到点自动取消,cancel 只用于提前释放,而我们恰恰不能提前。代价:
// 定时器存活至 deadline(有界:QPS × 超时值;hertz 的请求 ctx 源自每连接
// ctx、请求完成从不取消,没有可挂靠的「响应写完」钩子,提前释放与异步
// 正确性不可兼得——同步 handler 的提前释放正是本缺陷)。
//
// store 必须非 nil:构造期 fail-fast(#291,与 [NewLimiterMiddleware] 同
// 口径)——nil 会把解引用推迟到首个请求才 panic(裸 "nil pointer
// dereference",不指向「store 传错了」,且故障面从启动期挪到请求期)。
func NewTimeoutMiddleware(store *gov.Store) app.HandlerFunc {
	if store == nil {
		panic("hertz/governance: NewTimeoutMiddleware requires non-nil gov.Store")
	}
	return func(ctx context.Context, c *app.RequestContext) {
		// core.LookupPathKey 第三返回值是命中配置键（限流桶分片用）；超时
		// 面不需要，弃掉。core#269 出口的零分配游走实现替换本地物化切片版。
		if ms, _, ok := gov.LookupPathKey(store.Load().TimeoutMs, string(c.Method()), routePath(c)); ok && ms > 0 {
			d := time.Duration(ms) * time.Millisecond
			// #235:不在中间件返回时取消；到点取消由 context.WithTimeout 的
			// 内部定时器负责(Go 标准库语义),不早于 deadline。
			// #580:不再额外挂 time.AfterFunc(d, cancel)——那是第二份定时器,
			// 每请求多占一个 timer+闭包,且父 ctx 提前取消时 WithTimeout 已
			// 停掉内部定时器,AfterFunc 仍存活到 deadline。返回的 cancel 只
			// 用于提前释放,本中间件恰恰不能提前调用(见 godoc #235);显式
			// 引用以满足 govet lostcancel(返回的 cancel 须被使用)。
			tctx, cancel := context.WithTimeout(ctx, d) //nolint:gosec // G118: #235 禁止提前调用 cancel（异步 handler 需 ctx 存活至 deadline），到点取消由 WithTimeout 内部定时器负责
			_ = cancel
			ctx = tctx
		}
		c.Next(ctx)
	}
}

// lookupTimeoutKey 已退役（hertz#412，2026-11-30 深挖审计）：core#269 导出
// 泛型 [core/gov.LookupPathKey]（hertz#233 建议项 1 兑现），本包
// ~34 行同构本地实现（含物化切片的每请求分配）整体替换为 core 的零分配
// LastIndexByte 游走实现。
