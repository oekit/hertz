# API 兼容口径

> **口径单源**：三档分级、breaking 定义、`since` 复算公式、嵌套模块边界与
> `symbols` `remove` 纪律统一见
> [`oekit/matrix-tools/docs/api-lifecycle-guide.md`](https://github.com/oekit/matrix-tools/blob/main/docs/api-lifecycle-guide.md)；
> 本页只落本仓事实（承诺表 + 可复算依据），与该页冲突时以口径书为准。

本仓按 oekit 的 api-lifecycle 治理清单管理导出面稳定性：6 个模块（根 + 5 嵌套）
的 `api-lifecycle.yaml` 是声明面，各包 package doc 的 `// 生命周期: <级别>` 标记
是可执行面，`matrix-tools/scripts/api_lifecycle_gate.py`（判据源钉在
`data/matrix_tools_ref`）在 CI 双向核对「清单 ↔ 包注释标记 ↔ 生产包集合」三处
一致，并校验本承诺表与各模块清单的 level / since 逐条一致（新增包未登记 /
level 与标记不一致 / 标记缺失或重复 / 表格劈叉 ⇒ 红）。

## 三档定义

- **Experimental**：可随时改、删、拆，不承诺任何兼容；升级风险自负。适用于
  消费方为零、接口仍在演进的包。
- **Stable**：同一 minor 线内只允许 additive（新增导出符号、新增方法且给零值
  默认实现、新增错误值）；跨 minor 需要破坏性变更时，先走降级流程（降为
  Experimental + 公告）再改——降级是承诺的兑现方式，不是违约。
- **Deprecated**：本身仍按 Stable 兼容，但必须给替代符号与迁移路径；删除只在
  minor 版本边界，且 CHANGELOG 必须带 BREAKING 段。

`breaking = 改已有导出符号的签名 / 改可观测语义 / 改默认值 / 删导出符号`。
修 bug（行为向文档已声明语义收敛）不算 breaking。

## 本仓承诺

`since` 列即**承诺起点**（口径书第二节单一公式：当前级别承诺自哪一版起生效；
下表逐条与各模块 `api-lifecycle.yaml` 台账同源同值）：

| 模块 | 包 | 级别 | since | 说明 |
|---|---|---|---|---|
| 根模块 | `.`（根包） | Experimental | v0.5.1 | RunServer 生命周期编排 + hlog→logx 日志桥（Hertz 集成入口） |
| 根模块 | `adaptor` | Experimental | v0.22.0 | net/http 生态接入 Hertz（FileServer/embed/websocket + NativeStatic 族；v0.22.0 起 StaticFSHandler 缺失前缀目录构造期 panic） |
| 根模块 | `chainmw` | Experimental | v0.6.0 | core/chain 中间件栈接入 Hertz（Wrap / FromHertz） |
| 根模块 | `clientip` | Experimental | v0.8.4 | 客户端 IP 解析适配（采信判定交 pkg/convert 单源） |
| 根模块 | `governance` | Experimental | v0.5.1 | gov.Store → Hertz 治理中间件（govhertz 限流/超时） |
| 根模块 | `health` | Experimental | v0.5.1 | 健康检查端点（/ping、/health、/buildVersion + DB checker） |
| 根模块 | `metrics` | Experimental | v0.5.1 | Prometheus /metrics 端点（gzip/OpenMetrics 协商透传） |
| 根模块 | `nns` | Experimental | v0.5.1 | NNS 到 Hertz 的 Registry/Resolver/InstanceWatcher 适配 |
| 根模块 | `registry` | Experimental | v0.5.1 | ekit registry 抽象到 Hertz 的适配（注册/发现/实例转换） |
| 根模块 | `sse` | Experimental | v0.21.0 | SSE 流式推送（官方 protocol/sse 并发安全封装，pkg/sse 单源薄壳） |
| 根模块 | `transportx` | Experimental | v0.6.0 | RequestContext → core/transport 适配（hertzbridge 薄委托） |
| 根模块 | `versionh` | Experimental | v0.5.1 | 构建版本 HTTP 端点（Handler / BuildVersionResp） |
| 根模块 | `validatorh` | Experimental | v0.5.1 | 请求参数绑定与验证（底层单源 authx/validator；原嵌套模块已并回根模块） |
| crudh | `.` | Experimental | v0.2.0 | 通用 CRUD HTTP Handler（gormx/crud 数据层的 Hertz 适配） |
| health/redischeck | `.` | Experimental | v0.1.0 | Redis 健康检查器（go-redis 适配，依赖隔离嵌套模块） |
| hertzotel | `.` | Experimental | v0.1.0 | OTel tracing 集成（server/client，成对入口 NewServerTracing） |
| hertztracer | `.` | Experimental | v0.1.0 | OpenTracing tracing 集成（jaeger/zipkin 旧生态） |
| render | `.` | Experimental | v0.1.0 | 业务 Render 实现（JSON-RPC 2.0 / MessagePack / CSV） |

**为什么全量 Experimental**（两把尺，口径书第一节）：本仓 18 个生产包实测
下游生产消费方为 **0 个仓**——oekit 工作区（矩阵各仓除 hertz 自身）逐仓扫
`github.com/oekit/hertz` 及其子包的 import，生产与 `_test.go` 均 0 处（唯一
命中的 `oekit/matrix.go` 是 BOM 版本表元数据字符串、不算 import；`tracing/doc.go`、
`bootstrap/healthz`、`gormx/crud/doc.go` 等命中均为注释）；跨 org 消费者清单
（`matrix-tools/scripts/cross_org_consumers.json` 收录的 oagentkit / yi-nology
两 org 全部仓）逐仓扫亦 0 个仓。框架集成仓的真实消费方是工作区外的业务服务，
矩阵内自用（根包 ↔ 子包互调、`nns/tests` 测试模块）不计外部下游 ⇒ 按
「生产消费方为零的包默认 Experimental」「已上架待取货」口径全量标
Experimental；有下游接手或接口面冻结时再逐包评估转 Stable（转级时 since 按
「新级别生效的发布版本」重算，清单 + 包注释 + 本表三处同 PR 同步）。

## since 口径（可复算）

- **根模块 13 包**：本清单为首发清单且全量 Experimental（不承诺兼容，breaking
  不重置承诺起点），故逐包取「该包首次落地的已发布版本」——
  `git log --diff-filter=A -- <包目录>` 取首提交，`git tag --contains` 过滤
  顶层 `vX.Y.Z` 取首现 tag。本仓 git 历史始于 v0.5.1 init 提交（ekit 时代更早
  历史不在本仓版本线内），故 v0.5.1 落地的 8 包（含并回根模块的 validatorh）记 v0.5.1
  （adaptor 因 v0.22.0 公告
  breaking——StaticFSHandler 缺前缀目录改构造期 panic——按口径前移），
  v0.6.0 立包的 chainmw / transportx 记 v0.6.0，v0.8.4 立包的 clientip
  记 v0.8.4。
- **嵌套模块 5 包**：按版本线归属取各自 `<rel>/vX.Y.Z` 首发版——
  crudh / health/redischeck 自根 v0.15.0 train（2026-11-29）、
  hertzotel / hertztracer / render 自根 v0.19.0 train（2026-12-02）嵌套化首发，
  代码原样迁入、import 路径不变，自有版本线内零已公告 breaking ⇒ 均记 v0.1.0。
  嵌套化前在根线的历史 breaking（如 crudh v0.7.0 主键泛型化、v0.9.0 分页/排序，
  hertztracer v0.12.0 删 ServerOption 别名，sse v0.16.0 ResponderOption 别名化，
  根模块图面 v0.15.0/v0.19.0 两次 refactor!）按版本线归属计入根线叙事，逐包
  详证见各模块台账 reason。

复算命令（根模块 `PREFIX=""`；嵌套模块如 crudh `PREFIX="crudh/"`）：

```sh
sha=$(git log --diff-filter=A --format=%H -- <包目录> | tail -1)
git tag --contains "$sha" --sort=v:refname | grep -E "^${PREFIX}v[0-9]+\.[0-9]+\.[0-9]+$" | head -1
```

## 嵌套模块各自成册

`crudh/`、`health/redischeck/`、`hertzotel/`、`hertztracer/`、`render/`
自带 `go.mod`（module `github.com/oekit/hertz/<rel>`）与独立
tag 线（`<rel>/vX.Y.Z`），是**独立模块**：根模块清单不登记它们的包，它们各自
有 `api-lifecycle.yaml`，CI 对 6 个模块各跑一次门禁（判据按各自 `go.mod` 读
module 路径，replacement 只允许指向本模块内的符号）。`validatorh/` 已并回根
模块（2027-01，import 路径不变、无独立 go.mod/tag 线），其包由根模块清单登记。`nns/tests` 是测试专用
模块（不对外 go get，tracing/tests 先例，生产 `.go` 文件为零），不建清单、
不进门禁。

## 维护纪律

- 新增生产包 ⇒ 同步登记对应模块的 `api-lifecycle.yaml` + 在 package doc 加
  `// 生命周期: <级别>` 标记 + 本表加行，否则 CI 的 API Lifecycle job 判红；
- 包定级变更（升/降级）⇒ 清单、包注释标记与本表**同 PR 三处同步**；
- 退役导出符号 ⇒ 源码标 `// Deprecated:` 并在对应模块清单 `symbols:` 段登记
  since/remove/reason/replacement，到期未删即门禁红；
- 判据源升级 ⇒ 更新 `data/matrix_tools_ref`（40 位不可变 commit SHA），不按
  分支名取源。
