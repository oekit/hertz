# Changelog — oekit/hertz

由 ekit v0.34.0（git.enjoye.top/enjoydream/ekit，冻结维护）拆分而来。所有 notable 变更记录如下。

## [Unreleased]

### Added
- **health 软依赖降级（#6）**：`health.Degraded(err)` typed error——Checker 返回后
  `CheckResult.Status = "degraded"`、`Error` 填充，HTTP 仍 200（就绪不失败），
  `data.status` 可为 `"degraded"` 供告警识别；硬失败（error → 503）压过降级。
  `Degraded` 经 `Unwrap` 暴露底层错误（`errors.Is/As` 链可用）
- **health 错误脱敏可配置（#6）**：`health.WithVerboseErrors()`（默认关闭）。
  默认 `CheckResult.Error` 脱敏为 `"check failed"` / `"check degraded"`，
  不暴露 `err.Error()`（防连接串/凭据经 /health 泄漏）；开启后透出底层错误。
  timeout 标记不受影响
- **health 空路径跳过注册（#5）**：`WithPingPath("")` / `WithHealthPath("")` /
  `WithVersionPath("")` 各自独立跳过对应路由（三个端点互不耦合）
- 新子包 `hertz/health/redischeck`：`RedisChecker` / `NamedRedisChecker`
  （go-redis PING 检查器）

### Changed
- **health 私有版本响应副本删除（#5）**：`/buildVersion` 改经 `versionh.Handler`
  直接注册（唯一实现），删除包内 `buildVersionResp` / `buildVersionHandler` 重复副本

### Breaking
- **health Redis 检查器迁出根包（#4）**：`health.RedisChecker` /
  `health.NamedRedisChecker` 移至子包 `github.com/oekit/hertz/hertz/health/redischeck`。
  根包 `health` 只保留核心能力（stdlib `database/sql` 的 `DBChecker` + hertz），
  非 Redis 消费者 `go mod why -m github.com/redis/go-redis/v9` 报告
  "main module does not need it"（已验证）。
  **迁移**：
  ```go
  // 旧
  health.NamedRedisChecker("redis", rdb)
  // 新
  import "github.com/oekit/hertz/hertz/health/redischeck"
  redischeck.NamedRedisChecker("redis", rdb)
  ```
  未提供 Deprecated 转发器：转发签名需保留 `redis.Cmdable` 形参，会把 go-redis
  继续绑进根包 import 图，抵消拆分收益；少量消费者直接切换 import 即可

## [v0.5.0] — 2026-10-16

### Added
- 收编 `github.com/oekit/handler` 微库为本仓子包：`crudh`（泛型 CRUD Handler，
  直接消费 gormx `crud.Service`）、`validatorh`（Hertz 参数绑定+校验，ValidationError
  自动 400；分页绑定）、`versionh`（版本信息端点）；原独立微库同步退役，迁移方式：
  `github.com/oekit/handler/xxx` → `github.com/oekit/hertz/xxx`（包名不变）
- 新增直接依赖 `oekit/gormx v0.3.0`、`oekit/middleware v0.2.0`、`oekit/pkg v0.1.3`

## [v0.4.1] — 2026-10-16

- 结构与文档收口：README 定稿（模块路径维持 `github.com/oekit/hertz`，
  health/sse/render/adaptor/metrics 保持 `hertz/` 下层布局）

## [v0.3.6] — 2026-10-16

- **build**：`github.com/oekit/logx` v0.1.9 → v0.2.0，并新增
  `github.com/oekit/logx/hlog v0.1.0`（test-only 依赖：`hertz/log_test.go`）——
  logx 已拆分为嵌套多模块仓，`hlog` 成为目标模块（import 路径不变，
  根门面自此零框架依赖）；两 tag（`v0.2.0`/`hlog/v0.1.0`）推送后 CI 方可拉取，
  本地开发经 go.work replace 解析

## [v0.1.0] — 2026-10-15

自 ekit v0.34.0（git.enjoye.top/enjoydream/ekit，冻结维护）拆分而来的初始公开版本，完成拆分稳定化：模块路径统一为 `github.com/oekit/hertz`，多轮拆分/合并收敛至当前模块边界，组织基建（共享 CI workflow、golangci v2、Dependabot）就位。