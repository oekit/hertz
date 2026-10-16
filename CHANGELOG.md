# Changelog — oekit/hertz

由 ekit v0.34.0（git.enjoye.top/enjoydream/ekit，冻结维护）拆分而来。所有 notable 变更记录如下。




## [v0.5.0] — 2026-10-16

### Added
- 收编 `github.com/oekit/handler` 微库为本仓子包：`crudh`（泛型 CRUD Handler，
  直接消费 gormx `crud.Service`）、`validatorh`（Hertz 参数绑定+校验，ValidationError
  自动 400；分页绑定）、`versionh`（版本信息端点）；原独立微库同步退役，迁移方式：
  `github.com/oekit/handler/xxx` → `github.com/oekit/hertz/xxx`（包名不变）
- 新增直接依赖 `oekit/gormx v0.3.0`、`oekit/middleware v0.2.0`、`oekit/pkg v0.1.3`

## [v0.4.1] — 2026-10-16

- **回退 v0.4.0 的更名**：恢复模块名 `github.com/oekit/hertz` 与原目录结构
  （`hertz/` 核心子包、package hertz；health/sse/render/adaptor/metrics 回到 `hertz/` 下层）。
  v0.4.0（hertzx 路径）发布数小时内回退，无存量消费方

## [v0.3.7] — 2026-10-16

- ⚠️ 旧路径最后版本：模块已更名为 github.com/oekit/hertzx（v0.4.0 起使用新路径）；
  本版本代码与 v0.3.6 完全一致，仅 README 挂弃用通告

## [v0.3.6] — 2026-10-16

- **build**：`github.com/oekit/logx` v0.1.9 → v0.2.0，并新增
  `github.com/oekit/logx/hlog v0.1.0`（test-only 依赖：`hertz/log_test.go`）——
  logx 已拆分为嵌套多模块仓，`hlog` 成为目标模块（import 路径不变，
  根门面自此零框架依赖）；两 tag（`v0.2.0`/`hlog/v0.1.0`）推送后 CI 方可拉取，
  本地开发经 go.work replace 解析

## [v0.3.4] — 2026-10-15

- v0.3.4

## [v0.3.3] — 2026-10-15

- v0.3.3

## [v0.3.2] — 2026-10-15

- v0.3.2

## [v0.3.1] — 2026-10-15

- v0.3.1

## [v0.3.0] — 2026-10-15

- v0.3.0

## [v0.2.1] — 2026-10-15

- v0.2.1

## [v0.2.0] — 2026-10-15

- v0.2.0

## [v0.1.0] — 2026-10-15

- v0.1.0
