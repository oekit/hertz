# ⚠️ 已改名：oekit/hertz → oekit/hertzx

本模块已更名为 [oekit/hertzx](https://github.com/oekit/hertzx)（v0.4.0 起）——
避免与 cloudwego/hertz 命名混淆，与 redisx/gormx/logx 的 `-x` 系对齐。

- 旧路径 `github.com/oekit/hertz` 经 GitHub 重定向仍可拉取 ≤ v0.3.7
- 结构：原 `hertz/` 核心子包上收为根包（package hertzx），health/sse/render/adaptor/metrics
  上提一层；governance/nns/observability/registry 子树随新路径

```bash
go get github.com/oekit/hertz@v0.4.1
```
