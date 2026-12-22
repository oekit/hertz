module github.com/oekit/hertz/render

go 1.26.0

// 嵌套模块：业务 Render 实现（CSV/JSONRPC/MessagePack）——
// msgpack 重依赖隔离在此（hertz#430，#37 纪律）：hertz 是对外框架仓，
// 根 go.mod 平铺 msgpack 会让 go get hertz 的每个消费方都背序列化
// 依赖树，而生产构建图只有本包 1 个文件在用。
require (
	github.com/cloudwego/hertz v0.10.6
	github.com/oekit/pkg v0.86.0
	github.com/vmihailenco/msgpack/v5 v5.4.1
)

require (
	github.com/bytedance/gopkg v0.1.4 // indirect
	github.com/bytedance/sonic v1.16.0 // indirect
	github.com/bytedance/sonic/loader v0.5.3 // indirect
	github.com/cloudwego/base64x v0.1.7 // indirect
	github.com/cloudwego/gopkg v0.2.1 // indirect
	github.com/cloudwego/netpoll v0.7.5 // indirect
	github.com/fsnotify/fsnotify v1.10.1 // indirect
	github.com/klauspost/cpuid/v2 v2.4.2 // indirect
	github.com/tidwall/gjson v1.21.3 // indirect
	github.com/tidwall/match v1.2.0 // indirect
	github.com/tidwall/pretty v1.3.1 // indirect
	github.com/twitchyliquid64/golang-asm v0.15.1 // indirect
	github.com/vmihailenco/tagparser/v2 v2.0.0 // indirect
	golang.org/x/arch v0.34.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
)
