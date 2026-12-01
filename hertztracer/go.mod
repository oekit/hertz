module github.com/oekit/hertz/hertztracer

go 1.26.0

// 嵌套模块：Hertz server/client 的 OpenTracing tracing 集成——
// opentracing-go + hertz-contrib/tracer 重依赖隔离在此（hertz#430，#37 纪律）：
// OpenTracing 是老生态（jaeger/zipkin SDK）接入面，不进根 go.mod，
// OTel 生态走 hertzotel（同波拆分），两者都只各有本包 1 个文件在用。
require (
	github.com/cloudwego/hertz v0.10.6
	github.com/hertz-contrib/tracer v0.0.0-20230215022931-b246a2eb0173
	github.com/oekit/pkg v0.68.2
	github.com/opentracing/opentracing-go v1.2.0
)

require github.com/bytedance/gopkg v0.1.4

require (
	github.com/bytedance/sonic v1.15.0 // indirect
	github.com/bytedance/sonic/loader v0.5.0 // indirect
	github.com/cloudwego/base64x v0.1.6 // indirect
	github.com/cloudwego/gopkg v0.2.0 // indirect
	github.com/cloudwego/netpoll v0.7.5 // indirect
	github.com/fsnotify/fsnotify v1.5.4 // indirect
	github.com/klauspost/cpuid/v2 v2.2.9 // indirect
	github.com/tidwall/gjson v1.14.4 // indirect
	github.com/tidwall/match v1.1.1 // indirect
	github.com/tidwall/pretty v1.2.0 // indirect
	github.com/twitchyliquid64/golang-asm v0.15.1 // indirect
	golang.org/x/arch v0.0.0-20210923205945-b76863e36670 // indirect
	golang.org/x/sys v0.30.0 // indirect
	google.golang.org/protobuf v1.34.1 // indirect
)
