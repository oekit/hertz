module github.com/oekit/hertz/health/redischeck

go 1.26.0

// 嵌套模块：go-redis 健康检查器——go-redis 重依赖隔离在此
// （2026-11-29 治理拆分，#37 纪律；包级隔离自 #216 起升级为模块级）。
// 依赖 hertz 根的 health 包（Degraded 软依赖口径），replace 供本地/CI 联编。
require (
	github.com/cloudwego/hertz v0.10.6
	github.com/oekit/hertz v0.22.1
	github.com/redis/go-redis/v9 v9.24.1
)

require (
	github.com/beorn7/perks v1.0.1 // indirect
	github.com/bytedance/gopkg v0.1.4 // indirect
	github.com/bytedance/sonic v1.16.0 // indirect
	github.com/bytedance/sonic/loader v0.5.3 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/cloudwego/base64x v0.1.7 // indirect
	github.com/cloudwego/gopkg v0.2.1 // indirect
	github.com/cloudwego/netpoll v0.7.5 // indirect
	github.com/fsnotify/fsnotify v1.10.1 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/hertz-contrib/requestid v1.1.0 // indirect
	github.com/klauspost/cpuid/v2 v2.4.2 // indirect
	github.com/munnerz/goautoneg v0.0.0-20191010083416-a7dc8b61c822 // indirect
	github.com/oekit/authx v0.24.0 // indirect
	github.com/oekit/bootstrap v0.9.2 // indirect
	github.com/oekit/concurrency v0.55.0 // indirect
	github.com/oekit/core v0.25.0 // indirect
	github.com/oekit/core/transport/hertzbridge v0.1.2 // indirect
	github.com/oekit/logx v0.19.0 // indirect
	github.com/oekit/metrics v0.8.0 // indirect
	github.com/oekit/middleware v0.34.1 // indirect
	github.com/oekit/pkg v0.88.0 // indirect
	github.com/oekit/registry v0.12.1 // indirect
	github.com/oekit/tracing v0.11.0 // indirect
	github.com/pandatix/go-abnf v0.5.5 // indirect
	github.com/prometheus/client_golang v1.25.0 // indirect
	github.com/prometheus/client_model v0.6.3 // indirect
	github.com/prometheus/common v0.74.0 // indirect
	github.com/prometheus/procfs v0.23.0 // indirect
	github.com/tidwall/gjson v1.21.3 // indirect
	github.com/tidwall/match v1.2.0 // indirect
	github.com/tidwall/pretty v1.3.1 // indirect
	github.com/twitchyliquid64/golang-asm v0.15.1 // indirect
	go.opentelemetry.io/otel v1.48.0 // indirect
	go.opentelemetry.io/otel/trace v1.48.0 // indirect
	go.uber.org/atomic v1.12.0 // indirect
	golang.org/x/arch v0.34.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/time v0.16.0 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
)

replace github.com/oekit/hertz => ../../
