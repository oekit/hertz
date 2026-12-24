// engine.go —— 引擎级校验器接线（hertz v0.10.6 现役入口
// server.WithCustomValidatorFunc；WithValidateConfig/WithCustomValidator
// 均已 Deprecated）。
//
// # 为什么需要它（API 采纳度审计 2026-12-24）
//
// validatorh 的五个 BindXxx helper 自带显式 Validate 步——但**绕开 helper**
// 直接用 c.Bind / c.BindAndValidate / c.Validate 的调用点（hertz 原生用法）
// 在宿主未接线校验器时静默走 hertz 缺省 tagexpr（vd tag）语义——与本项目
// 全矩阵统一的 authx/validator（validate tag + ValidationError 结构化错误）
// 语义分叉：「以为绑了没校验」的跨源不一致正是审计指出的形态。
// EngineOption 把 authx 校验器注到引擎层：全引擎（含 crudh 泛型 handler、
// 业务裸 c.Bind）统一 validate tag 口径与错误分类。
//
// # 与 helper 的关系
//
// helper（BindQuery/BindJSON/…）**保持显式两步不变**：ut.PerformRequest 不经
// 引擎 binder（测试形态），helper 必须在任何接线状态下语义一致。引擎已接线
// 时 helper 内的显式 Validate 与引擎校验是同一校验器的幂等重跑（go-playground
// schema 缓存，代价可忽略）。
//
// # 静默回落防线
//
// 宿主既不用 helper 又不接 EngineOption 时，hertz 缺省 tagexpr 语义生效
// （vd tag）——这条「漏接线静默换语义」的面由 bootstrap 文档与本包测试钉住；
// 消费方统一走 helper 或接线 EngineOption 两条路之一。
package validatorh

import (
	"reflect"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/app/server/binding"
	"github.com/cloudwego/hertz/pkg/common/config"
	"github.com/oekit/authx/validator"
)

// EngineOption 返回把 authx/validator（validate tag）注入 hertz 引擎的
// server option：server.New(validatorh.EngineOption()) 后，全引擎的
// c.Bind / c.BindAndValidate / c.Validate（含不经本包 helper 的调用点）
// 都按 validate tag 校验，错误为 authx 的 ValidationError（结构化字段错误，
// mw.Fail 可分类）。
//
// tag 无 validate 字段的类型被 hertz 的 tag 分析缓存跳过（零校验面零开销，
// MakeValidatorFunc 内建）。
//
// ⚠️ 与 helper 并存语义：helper 的显式 Validate 与引擎校验幂等同源，接线后
// helper 行为不变；ut.PerformRequest 不经引擎 binder，helper 的显式步骤
// 在测试里仍是唯一生效面（刻意保留，见文件头）。
func EngineOption() config.Option {
	return server.WithCustomValidatorFunc(binding.MakeValidatorFunc(authxStructValidator{}))
}

// authxStructValidator 把 authx/validator 的 Default() 单例适配成 hertz
// binding.StructValidator（MakeValidatorFunc 消费面：ValidateStruct +
// ValidateTag；Engine 仅 tagexpr 缺省校验器使用，本适配器不提供引擎对象）。
type authxStructValidator struct{}

// ValidateTag 与 authx/validator 的 tag 口径一致（go-playground validate）。
func (authxStructValidator) ValidateTag() string { return "validate" }

// Engine 返回 nil：hertz 仅缺省 tagexpr 校验器在内部使用 Engine 对象；
// 自定义校验器路径（MakeValidatorFunc）不消费它。
func (authxStructValidator) Engine() interface{} { return nil }

// ValidateStruct 校验目标结构体。⚠ 接口签名是 interface{}，但 hertz 的
// MakeValidatorFunc 闭包传入的是 **reflect.Value 装箱**（validator.go:82
// `s.ValidateStruct(rv)`，rv 是 reflect.Value）——先解箱再解引用，否则
// reflect.ValueOf(嵌套) 会把「reflect.Value 自身的 struct」当校验目标，
// tag 校验打在空壳上恒通过（实测踩中：required 漏报）。
// nil 链与非结构体无 tag 校验面，直接放行；校验本体走 authx Default()
// （panic 不出网契约 #115 与全矩阵同源）。
func (authxStructValidator) ValidateStruct(v interface{}) error {
	rv, ok := v.(reflect.Value)
	if !ok {
		rv = reflect.ValueOf(v)
	}
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return nil
	}
	return validator.Validate(rv.Interface())
}
