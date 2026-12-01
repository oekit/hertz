package registry

import (
	"context"
	"time"

	hregistry "github.com/cloudwego/hertz/pkg/app/server/registry"
	nnsreg "github.com/oekit/nns/registry"
	"github.com/oekit/pkg/errors"
	ereg "github.com/oekit/registry"
	"github.com/oekit/registry/sdbridge"
)

// hertzRegistry 将 ekit [ereg.Registrar] 适配为 Hertz [hregistry.Registry]。
//
// 薄壳化（治理审计 Lane-3 中#4，nns#296「nns registry 下沉」的直连形态续篇）：
// 配置面（权重/服务名兜底、单次预算）与执行骨架（预算化 (反)注册，内部
// sdbridge.RegisterWithBudget/DeregisterWithBudget）已收口单源
// [nnsreg.RegisterCore]（github.com/oekit/nns/registry，与 kitex/registry、
// hertz/nns、kitex/nns 四薄壳同源）；本类型只保留 Hertz 特化面——
// [hregistry.Registry] 接口满足、hregistry.Info 转换与错误包装（前缀留领域皮）。
//
// 与 nns 包 NewRegistry（经 ServiceClient 注册，支持 mock 模式）不同，本
// adapter 直连 registrar：registrar 构造期固定且非 nil，无 mock/降级门控
// （裁决：mock 是 ServiceClient 生命周期属性，直连形态不补——注册失败就该
// 显式报错，见 [nnsreg.RegisterCore] mock 裁决段）。
type hertzRegistry struct {
	core *nnsreg.RegisterCore
}

var _ hregistry.Registry = (*hertzRegistry)(nil)

// 零 breaking 契约（Lane-3 中#4）：选项构造与构造签名逐字钉住——单源替换
// 若破坏任一形态（签名/类型/返回类型），此处编译期即失败。
var (
	_ func(int) RegistryOption           = WithDefaultWeight
	_ func(string) RegistryOption        = WithDefaultServiceName
	_ func(time.Duration) RegistryOption = WithRegisterTimeout
	_ func(time.Duration) RegistryOption = WithDeregisterTimeout
)

var _ func(ereg.Registrar, ...RegistryOption) hregistry.Registry = NewRegistry

// RegistryOption 是 [NewRegistry] 的配置选项函数类型；薄壳化后即为
// [nnsreg.RegisterOption] 的别名（单源选项集，kitex/registry、hertz/nns、
// kitex/nns 同一类型）——消费方 import 面与调用面零变化。
type RegistryOption = nnsreg.RegisterOption

// WithDefaultWeight 设置当 Hertz Info.Weight 为 0 时使用的默认权重。
// 默认值 [ereg.DefaultInstanceWeight]（10，#214 常量收口）。
// 语义单源见 [nnsreg.WithDefaultWeight]。
func WithDefaultWeight(w int) RegistryOption {
	return nnsreg.WithDefaultWeight(w)
}

// WithDefaultServiceName 设置当 Hertz Info.ServiceName 为空时使用的兜底服务名
// （#336，对齐 kitex WithDefaultServiceName/#93 口径）：hertz server 未显式
// 配服务名时 Info.ServiceName 为空串，不兜底会被 sdbridge.ToInstance →
// registry.InfoFrom 硬报 "registry: service name is empty"。不设置且
// Info.ServiceName 为空时保持 fail-closed（原报错语义不变）。
// 语义单源见 [nnsreg.WithDefaultServiceName]。
func WithDefaultServiceName(name string) RegistryOption {
	return nnsreg.WithDefaultServiceName(name)
}

// WithRegisterTimeout 设置 Register 的单次预算（#336，对齐 kitex #191 口径）。
// 缺省 3s（[sdbridge.DefaultRegisterBudget]）。d <= 0 构造期 panic
// （fail-fast：预算是防拖死启动序列的护栏），panic 文案保留历史领域前缀
// （"hertz registry: ..."，经 [nnsreg.WithErrorPrefix] 注入拼装）。
// 语义单源见 [nnsreg.WithRegisterTimeout]。
func WithRegisterTimeout(d time.Duration) RegistryOption {
	return nnsreg.WithRegisterTimeout(d)
}

// WithDeregisterTimeout 设置 Deregister 的单次预算（#336，对齐 kitex #191
// 口径）。语义与约束同 [WithRegisterTimeout]；本预算应小于 bootstrap 给
// 关停 closer 的超时。语义单源见 [nnsreg.WithDeregisterTimeout]。
func WithDeregisterTimeout(d time.Duration) RegistryOption {
	return nnsreg.WithDeregisterTimeout(d)
}

// NewRegistry 将 ekit [ereg.Registrar] 适配为 Hertz [hregistry.Registry]。
//
// 返回的 Registry 可直接传给 Hertz Server 的 [server.WithRegistry] 选项。
// Hertz 在 server.Spin 启动时自动调用 Register，退出时调用 Deregister。
//
// reg 为 nil 时 panic——此前无校验，nil 接口上的 r.reg.Register(...) 会拖到
// engine.Spin 的注册路径（hertz 内部 goroutine）才 panic，症状是「启动期
// 未知来源 panic」；本包与 nns 包两个 Registry 适配器对同一错误形态统一为
// 构造期 fail-fast（#219，文案口径对齐 nns 包 NewRegistry）。nil fail-fast
// 的实现单源自 [sdbridge.EnsureNotNil]（#216 消费，panic 文案逐字不变）。
//
// 薄壳化后经 [nnsreg.NewRegisterCore] 直连形态构造核心，并前置注入领域
// 错误前缀（"hertz registry: "，先于用户选项执行 → 预算选项 panic 文案
// 确定性），历史 panic/错误文案逐字保留。
func NewRegistry(reg ereg.Registrar, opts ...RegistryOption) hregistry.Registry {
	sdbridge.EnsureNotNil(reg, "hertz: NewRegistry", "registrar")
	return &hertzRegistry{core: nnsreg.NewRegisterCore(reg,
		append([]nnsreg.RegisterOption{nnsreg.WithErrorPrefix("hertz registry: ")}, opts...)...)}
}

// Register 将 Hertz 服务实例注册到 ekit 注册中心。
//
// 框架参数校验与 Info 转换（[toInstance]，weight/服务名兜底）留领域皮；
// 单次预算（#317，kitex #191 的 hertz 孪生）收口单源
// [nnsreg.RegisterCore.RegisterInstance]（内部 sdbridge.RegisterWithBudget）：
// hregistry.Registry 接口无 ctx，框架在 engine.Spin 时自动 Register——缺省
// 预算 sdbridge.DefaultRegisterBudget（3s）内注册中心不可达则失败返回，不再
// 退化为 SDK 内部阻塞时长拖住启动序列；错误包装与文案不变（前缀留领域皮）。
func (r *hertzRegistry) Register(info *hregistry.Info) error {
	inst, err := toInstance(info, r.core.DefaultWeight(), r.core.DefaultServiceName())
	if err != nil {
		return errors.Wrapf(err, "hertz registry: register")
	}
	if err := r.core.RegisterInstance(context.Background(), inst); err != nil {
		return errors.Wrapf(err, "hertz registry: register %s", info.ServiceName)
	}
	return nil
}

// Deregister 从 ekit 注册中心注销 Hertz 服务实例。
//
// 转换与门控对称 [hertzRegistry.Register]；单次预算（#317）收口单源
// [nnsreg.RegisterCore.DeregisterInstance]（内部 sdbridge.DeregisterWithBudget）：
// server 优雅关停路径的 Deregister 不再有无限预算，注册中心不可达时最多
// 阻塞缺省预算（3s），不再拖死关停序列。
func (r *hertzRegistry) Deregister(info *hregistry.Info) error {
	inst, err := toInstance(info, r.core.DefaultWeight(), r.core.DefaultServiceName())
	if err != nil {
		return errors.Wrapf(err, "hertz registry: deregister")
	}
	if err := r.core.DeregisterInstance(context.Background(), inst); err != nil {
		return errors.Wrapf(err, "hertz registry: deregister %s", info.ServiceName)
	}
	return nil
}

// toInstance 将 Hertz registry.Info 转换为 ekit ereg.Instance
// （weight <= 0 时使用 defaultWeight 兜底；ServiceName 空串时用
// defaultServiceName 兜底——均空保持 fail-closed，委托 [sdbridge.ToInstance]）。
// 框架 Info 转换留领域皮（Lane-3 中#4 薄壳裁决）；defaultWeight/
// defaultServiceName 经 [nnsreg.RegisterCore] 访问器读单源配置面，
// 不再自持字段副本分叉。
func toInstance(info *hregistry.Info, defaultWeight int, defaultServiceName string) (ereg.Instance, error) {
	if info == nil {
		return ereg.Instance{}, errors.New("info is nil")
	}
	name := info.ServiceName
	if name == "" {
		name = defaultServiceName
	}
	return sdbridge.ToInstance(name, info.Addr, info.Weight, defaultWeight, info.Tags)
}
