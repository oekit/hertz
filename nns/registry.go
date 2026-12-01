package nns

import (
	"context"
	"time"

	hregistry "github.com/cloudwego/hertz/pkg/app/server/registry"
	nnsclient "github.com/oekit/nns/client"
	nnsreg "github.com/oekit/nns/registry"
	"github.com/oekit/pkg/errors"
	ereg "github.com/oekit/registry"
)

// Registry 包装 nns ServiceClient，实现 Hertz server/registry.Registry。
//
// 薄壳化（治理审计「nns registry 下沉」）：配置面（权重/服务名兜底、单次
// 预算）与执行骨架（服务名三级兜底链、Info→Instance 构造、mock/降级门控、
// 预算化 (反)注册）已收口单源 [nnsreg.RegisterCore]（github.com/oekit/nns/
// registry，与 kitex/nns 同源）；本类型只保留 Hertz 特化面——
// [hregistry.Registry] 接口满足、hregistry.Info 转换与带 ctx 的扩展点。
//
// 与 registry.NewRegistry（薄适配，直接调 registrar）不同，本 adapter 使用
// ServiceClient 注册到其 registrar 接口，支持 mock 模式（registrar 为 nil
// 时静默跳过）。
//
// 导出为具体类型（而非只返回接口）：Hertz 的 [hregistry.Registry] 接口
// 没有 ctx 形参，本类型额外提供带 ctx 的
// [Registry.RegisterContext] / [Registry.DeregisterContext]。
type Registry struct {
	core *nnsreg.RegisterCore
}

var _ hregistry.Registry = (*Registry)(nil)

// ContextRegistry 是带 ctx 的注册扩展点：Hertz 的 [hregistry.Registry]
// 接口没有 ctx 形参（engine 在 Spin/Shutdown 时调用 Register/Deregister），
// 需要取消/超时的场景用本接口显式传 ctx。
type ContextRegistry interface {
	// RegisterContext 带 ctx 注册服务实例。
	RegisterContext(ctx context.Context, info *hregistry.Info) error
	// DeregisterContext 带 ctx 注销服务实例。
	DeregisterContext(ctx context.Context, info *hregistry.Info) error
}

var _ ContextRegistry = (*Registry)(nil)

// RegistryOption 是 [NewRegistry] 的配置选项函数类型；下沉后即为
// [nnsreg.RegisterOption] 的别名（单源选项集，kitex/nns 同一类型）。
type RegistryOption = nnsreg.RegisterOption

// WithDefaultWeight 设置当 Hertz Info.Weight 为 0 时使用的默认权重。
// 缺省值 [ereg.DefaultInstanceWeight]（10，#214 常量收口）。
// 语义单源见 [nnsreg.WithDefaultWeight]。
func WithDefaultWeight(w int) RegistryOption {
	return nnsreg.WithDefaultWeight(w)
}

// WithDefaultServiceName 设置当 Hertz Info.ServiceName 为空时使用的兜底
// 服务名（#336，对齐 kitex/nns 三级兜底口径）：兜底顺序为显式本项 →
// ServiceClient Init 声明的自身服务名（GetLocalService）。均为空时保持
// fail-closed（原报错语义不变）。语义单源见 [nnsreg.WithDefaultServiceName]。
func WithDefaultServiceName(name string) RegistryOption {
	return nnsreg.WithDefaultServiceName(name)
}

// WithRegisterTimeout 设置 Register 的单次预算（#336，对齐 kitex/nns #212
// 口径）。缺省 3s（[nnsreg.RegisterCore] 构造内置 sdbridge.DefaultRegisterBudget）。
// d <= 0 构造期 panic（fail-fast，前缀统一为 "nns registry: ..."）。
// 语义单源见 [nnsreg.WithRegisterTimeout]。
func WithRegisterTimeout(d time.Duration) RegistryOption {
	return nnsreg.WithRegisterTimeout(d)
}

// WithDeregisterTimeout 设置 Deregister 的单次预算（#336，对齐 kitex/nns
// #212 口径）。语义与约束同 [WithRegisterTimeout]；本预算应小于 bootstrap
// 给关停 closer 的超时。语义单源见 [nnsreg.WithDeregisterTimeout]。
func WithDeregisterTimeout(d time.Duration) RegistryOption {
	return nnsreg.WithDeregisterTimeout(d)
}

// NewRegistry 创建基于 NNS ServiceClient 的 Hertz Registry。
//
// 返回的 Registry 可直接传给 Hertz Server 的 [server.WithRegistry] 选项。
// Hertz 在 server.Spin 启动时自动调用 Register，退出时调用 Deregister。
//
// 推荐通过 NNSClient.ServiceClient() 访问底层 client：
//
//	nnshertz.NewRegistry(nnsc.ServiceClient())
//
// client 为 nil 时 panic——与同包 [NewInstanceWatcher] 的 nil discoverer
// 口径一致（构造期配置错误，启动即暴露），避免运行期空指针。
//
// ⚠️ 此处的 nil fail-fast 保留手写 `c == nil` 判定、不改收口
// [nnsreg.RegisterCore] 构造内的同款判定（#216）：本参数是具体类型
// *nnsclient.ServiceClient——类型化 nil 指针装箱进 any 后 `dep == nil`
// 恒为 false（EnsureNotNil 文档明示的范围外），照搬会静默放行 nil client、
// 把 panic 拖到运行期空指针，恰是 #219 要消灭的形态。本层预检保留历史
// panic 文案（"hertz: NewRegistry requires non-nil client"）。
//
// ⚠️ 返回类型为具体类型 *Registry（实现 [hregistry.Registry] 接口）：为的
// 是让带 ctx 的注册方法可直接调用。
func NewRegistry(c *nnsclient.ServiceClient, opts ...RegistryOption) *Registry {
	if c == nil {
		panic("hertz: NewRegistry requires non-nil client")
	}
	return &Registry{core: nnsreg.NewServiceClientCore(c, opts...)}
}

// Register 将 Hertz 服务实例注册到 NNS 注册中心。
//
// Hertz 的 [hregistry.Registry] 接口没有 ctx 形参（engine 在 Spin 时调用），
// 单次预算（#317，kitex #212 的 hertz 孪生）收口单源
// [nnsreg.RegisterCore.RegisterInstance]（内部 sdbridge.RegisterWithBudget）：
// 注册中心不可达时最多阻塞缺省预算 3s，不再无界阻塞；需要自定义预算/取消
// 的场景用 [Registry.RegisterContext]。
func (r *Registry) Register(info *hregistry.Info) error {
	inst, err := r.buildInstance(info)
	if err != nil {
		return err
	}
	return r.core.RegisterInstance(context.Background(), inst)
}

// RegisterContext 与 [Registry.Register] 同语义，但显式传入 ctx
// （可取消/超时）。ctx 完全由调用方管理（直调透传，不叠加预算）。
func (r *Registry) RegisterContext(ctx context.Context, info *hregistry.Info) error {
	inst, err := r.buildInstance(info)
	if err != nil {
		return err
	}
	return r.core.RegisterInstanceContext(ctx, inst)
}

// Deregister 从 NNS 注册中心注销 Hertz 服务实例。
// 与 Register 对称：保留 tags 并走 defaultWeight 兜底，
// 依赖 metadata/权重匹配的注册中心才能正确注销。
// 优雅关停路径的单次预算（#317）收口单源
// [nnsreg.RegisterCore.DeregisterInstance]：注册中心不可达时最多阻塞缺省
// 预算（3s），不再拖死关停序列。
func (r *Registry) Deregister(info *hregistry.Info) error {
	inst, err := r.buildInstance(info)
	if err != nil {
		return err
	}
	return r.core.DeregisterInstance(context.Background(), inst)
}

// DeregisterContext 与 [Registry.Deregister] 同语义，但显式传入 ctx
// （可取消/超时）。ctx 完全由调用方管理（直调透传，不叠加预算）。
func (r *Registry) DeregisterContext(ctx context.Context, info *hregistry.Info) error {
	inst, err := r.buildInstance(info)
	if err != nil {
		return err
	}
	return r.core.DeregisterInstanceContext(ctx, inst)
}

// buildInstance 把 Hertz Info 转为 ereg.Instance：框架参数校验（info==nil
// 拒绝，历史文案保留）留在薄壳；服务名三级兜底 + weight 兜底 + tags 保留
// 委托单源 [nnsreg.RegisterCore.BuildInstance]（错误前缀统一为
// "nns registry: "，语义不变）。
func (r *Registry) buildInstance(info *hregistry.Info) (ereg.Instance, error) {
	if info == nil {
		return ereg.Instance{}, errors.New("nns-hertz registry: info is nil")
	}
	return r.core.BuildInstance(info.ServiceName, info.Addr, info.Weight, info.Tags)
}
