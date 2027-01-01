module github.com/oekit/hertz/crudh

go 1.26.0

// 嵌套模块：框架无关 CRUD Service 的 hertz HTTP handler 适配——
// gormx/gorm 重依赖隔离在此（2026-11-29 治理拆分，#37 纪律）。
// 依赖根模块的 validatorh 包（validatorh 已并回 hertz 根模块，import 路径不变），
// replace 供本地/CI 联编，下游按 require 版本解析（先例同 health/redischeck：
// replace 不随发布生效）。
require (
	github.com/cloudwego/hertz v0.10.6
	github.com/oekit/gormx v0.23.3
	github.com/oekit/hertz v0.22.9
	github.com/oekit/middleware v0.34.7
	github.com/oekit/pkg v0.94.4
)

require gorm.io/gorm v1.31.2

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
	github.com/gabriel-vasile/mimetype v1.4.17 // indirect
	github.com/go-playground/locales v0.14.2 // indirect
	github.com/go-playground/universal-translator v0.18.2 // indirect
	github.com/go-playground/validator/v10 v10.30.6 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/hertz-contrib/requestid v1.1.0 // indirect
	github.com/jinzhu/inflection v1.0.0 // indirect
	github.com/jinzhu/now v1.1.5 // indirect
	github.com/klauspost/cpuid/v2 v2.4.2 // indirect
	github.com/leodido/go-urn v1.5.0 // indirect
	github.com/munnerz/goautoneg v0.0.0-20191010083416-a7dc8b61c822 // indirect
	github.com/oekit/authx v0.26.3 // indirect
	github.com/oekit/concurrency v0.55.8 // indirect
	github.com/oekit/core v0.25.6 // indirect
	github.com/oekit/core/transport/hertzbridge v0.1.3 // indirect
	github.com/oekit/logx v0.20.2 // indirect
	github.com/oekit/metrics v0.8.4 // indirect
	github.com/oekit/registry v0.12.4 // indirect
	github.com/oekit/tracing v0.11.2 // indirect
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
	golang.org/x/arch v0.34.0 // indirect
	golang.org/x/crypto v0.62.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	golang.org/x/time v0.16.0 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
)

replace github.com/oekit/hertz => ../
