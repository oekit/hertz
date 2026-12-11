module github.com/oekit/hertz/validatorh

go 1.26.0

// 嵌套模块：hertz 请求校验 handler——authx/validator 重依赖隔离在此
// （2026-11-29 治理拆分，#37 纪律）：hertz 是对外框架仓，根 go.mod 平铺
// authx 会让 go get hertz 的每个消费方都背身份层模块图。
// 隔离方向「父←子」：只 import hertz 根的消费者不拉进 authx。
require (
	github.com/cloudwego/hertz v0.10.6
	github.com/oekit/authx v0.19.0
	github.com/oekit/pkg v0.79.0
)

require (
	github.com/bytedance/gopkg v0.1.4 // indirect
	github.com/bytedance/sonic v1.15.0 // indirect
	github.com/bytedance/sonic/loader v0.5.0 // indirect
	github.com/cloudwego/base64x v0.1.6 // indirect
	github.com/fsnotify/fsnotify v1.5.4 // indirect
	github.com/gabriel-vasile/mimetype v1.4.15 // indirect
	github.com/go-playground/locales v0.14.1 // indirect
	github.com/go-playground/universal-translator v0.18.1 // indirect
	github.com/go-playground/validator/v10 v10.30.1 // indirect
	github.com/klauspost/cpuid/v2 v2.2.9 // indirect
	github.com/leodido/go-urn v1.5.0 // indirect
	github.com/oekit/logx v0.15.1 // indirect
	github.com/tidwall/gjson v1.14.4 // indirect
	github.com/tidwall/match v1.1.1 // indirect
	github.com/tidwall/pretty v1.2.0 // indirect
	github.com/twitchyliquid64/golang-asm v0.15.1 // indirect
	golang.org/x/arch v0.0.0-20210923205945-b76863e36670 // indirect
	golang.org/x/crypto v0.48.0 // indirect
	golang.org/x/sys v0.41.0 // indirect
	golang.org/x/text v0.34.0 // indirect
	google.golang.org/protobuf v1.34.1 // indirect
)
