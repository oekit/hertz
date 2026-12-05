module github.com/oekit/hertz/render

go 1.26.0

// 嵌套模块：业务 Render 实现（CSV/JSONRPC/MessagePack）——
// msgpack 重依赖隔离在此（hertz#430，#37 纪律）：hertz 是对外框架仓，
// 根 go.mod 平铺 msgpack 会让 go get hertz 的每个消费方都背序列化
// 依赖树，而生产构建图只有本包 1 个文件在用。
require (
	github.com/cloudwego/hertz v0.10.6
	github.com/oekit/pkg v0.70.1
	github.com/vmihailenco/msgpack/v5 v5.4.1
)

require (
	github.com/bytedance/gopkg v0.1.4 // indirect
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
	github.com/vmihailenco/tagparser/v2 v2.0.0 // indirect
	golang.org/x/arch v0.0.0-20210923205945-b76863e36670 // indirect
	golang.org/x/sys v0.30.0 // indirect
	google.golang.org/protobuf v1.34.1 // indirect
)
