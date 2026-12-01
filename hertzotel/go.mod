module github.com/oekit/hertz/hertzotel

go 1.26.0

// 嵌套模块：Hertz server/client 的 OpenTelemetry tracing 集成——
// hertz-contrib/obs-opentelemetry/tracing 重依赖隔离在此（hertz#430，#37 纪律）：
// OTel SDK 全树不进根 go.mod，OpenTracing 老生态走 hertztracer（同波拆分），
// 生产构建图只有本包 1 个文件在用。
require (
	github.com/cloudwego/hertz v0.10.6
	github.com/hertz-contrib/obs-opentelemetry/tracing v0.4.1
	github.com/oekit/logx v0.14.0
)

require (
	github.com/bytedance/gopkg v0.1.4 // indirect
	github.com/bytedance/sonic v1.15.0 // indirect
	github.com/bytedance/sonic/loader v0.5.0 // indirect
	github.com/cloudwego/base64x v0.1.6 // indirect
	github.com/cloudwego/gopkg v0.2.0 // indirect
	github.com/cloudwego/netpoll v0.7.5 // indirect
	github.com/fsnotify/fsnotify v1.5.4 // indirect
	github.com/go-logr/logr v1.3.0 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/klauspost/cpuid/v2 v2.2.9 // indirect
	github.com/tidwall/gjson v1.14.4 // indirect
	github.com/tidwall/match v1.1.1 // indirect
	github.com/tidwall/pretty v1.2.0 // indirect
	github.com/twitchyliquid64/golang-asm v0.15.1 // indirect
	go.opentelemetry.io/otel v1.20.0 // indirect
	go.opentelemetry.io/otel/metric v1.20.0 // indirect
	go.opentelemetry.io/otel/sdk v1.20.0 // indirect
	go.opentelemetry.io/otel/trace v1.20.0 // indirect
	golang.org/x/arch v0.0.0-20210923205945-b76863e36670 // indirect
	golang.org/x/sys v0.30.0 // indirect
	google.golang.org/protobuf v1.34.1 // indirect
)
