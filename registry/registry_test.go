package registry

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app/client/discovery"
	hregistry "github.com/cloudwego/hertz/pkg/app/server/registry"
	nnsreg "github.com/oekit/nns/registry"
	ereg "github.com/oekit/registry"
	registrymocks "github.com/oekit/registry/registrymocks"
)

func TestNewRegistry(t *testing.T) {
	mock := &registrymocks.Registrar{}
	r := NewRegistry(mock)
	if r == nil {
		t.Fatal("NewRegistry returned nil")
	}
}

// TestNewRegistry_NilRegistrarPanics 回归（#219）：nil Registrar 必须**构造期**
// panic——此前无校验，nil 接口上的 r.reg.Register(...) 拖到 engine.Spin 的
// 注册路径（hertz 内部 goroutine）才 panic，症状是「启动期未知来源 panic」。
// 文案口径与 nns 包 NewRegistry（"requires non-nil client"）对齐，两个
// Registry 适配器对同一错误形态统一为构造期 fail-fast。
func TestNewRegistry_NilRegistrarPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("NewRegistry(nil) must panic (构造期配置错误, #219)")
		}
	}()
	NewRegistry(nil)
}

func TestRegistry_Register(t *testing.T) {
	mock := &registrymocks.Registrar{}
	r := NewRegistry(mock)

	addr := &net.TCPAddr{IP: net.ParseIP("10.0.0.1"), Port: 8080}
	info := &hregistry.Info{
		ServiceName: "test-service",
		Addr:        addr,
		Weight:      15,
		Tags:        map[string]string{"env": "prod"},
	}

	if err := r.Register(info); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	if len(mock.Registered) != 1 {
		t.Fatalf("expected 1 registered, got %d", len(mock.Registered))
	}

	inst := mock.Registered[0]
	if inst.Service != "test-service" {
		t.Errorf("Service = %q, want %q", inst.Service, "test-service")
	}
	if inst.IP != "10.0.0.1" {
		t.Errorf("IP = %q, want %q", inst.IP, "10.0.0.1")
	}
	if inst.Port != 8080 {
		t.Errorf("Port = %d, want %d", inst.Port, 8080)
	}
	if inst.Weight != 15 {
		t.Errorf("Weight = %f, want 15", inst.Weight)
	}
}

func TestRegistry_Register_NilInfo(t *testing.T) {
	mock := &registrymocks.Registrar{}
	r := NewRegistry(mock)

	if err := r.Register(nil); err == nil {
		t.Error("expected error for nil info, got nil")
	}
}

func TestRegistry_Register_RegistrarError(t *testing.T) {
	mock := &registrymocks.Registrar{RegErr: errors.New("register failed")}
	r := NewRegistry(mock)

	addr := &net.TCPAddr{IP: net.ParseIP("10.0.0.1"), Port: 8080}
	info := &hregistry.Info{ServiceName: "svc", Addr: addr}

	if err := r.Register(info); err == nil {
		t.Error("expected error, got nil")
	}
}

func TestRegistry_Deregister(t *testing.T) {
	mock := &registrymocks.Registrar{}
	r := NewRegistry(mock)

	addr := &net.TCPAddr{IP: net.ParseIP("10.0.0.1"), Port: 8080}
	info := &hregistry.Info{ServiceName: "svc", Addr: addr}

	if err := r.Deregister(info); err != nil {
		t.Fatalf("Deregister() error = %v", err)
	}
	if len(mock.Deregistered) != 1 {
		t.Fatalf("expected 1 deregistered, got %d", len(mock.Deregistered))
	}
}

func TestNewResolver(t *testing.T) {
	mock := &registrymocks.Discoverer{}
	r := NewResolver(mock)
	if r == nil {
		t.Fatal("NewResolver returned nil")
	}
}

func TestResolver_Target(t *testing.T) {
	mock := &registrymocks.Discoverer{}
	r := NewResolver(mock)

	// 无 Tags
	got := r.Target(context.Background(), &discovery.TargetInfo{Host: "echo-service"})
	if got != "echo-service" {
		t.Errorf("Target() = %q, want %q", got, "echo-service")
	}

	// 有 Tags
	got = r.Target(context.Background(), &discovery.TargetInfo{
		Host: "echo-service",
		Tags: map[string]string{"env": "prod"},
	})
	// Tags map 遍历顺序不确定，只检查包含关键部分
	if !strings.HasPrefix(got, "echo-service?") {
		t.Errorf("Target() = %q, want prefix %q", got, "echo-service?")
	}
}

func TestResolver_Resolve(t *testing.T) {
	mock := &registrymocks.Discoverer{
		Instances: []ereg.Instance{
			{Service: "echo", IP: "10.0.0.1", Port: 8080, Weight: 10, Metadata: map[string]string{"v": "1"}},
			{Service: "echo", IP: "10.0.0.2", Port: 8081, Weight: 20, Metadata: map[string]string{"v": "2"}},
		},
	}
	r := NewResolver(mock)

	result, err := r.Resolve(context.Background(), "echo")
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}

	if result.CacheKey != "echo" {
		t.Errorf("CacheKey = %q, want %q", result.CacheKey, "echo")
	}
	if len(result.Instances) != 2 {
		t.Fatalf("len(Instances) = %d, want 2", len(result.Instances))
	}

	if result.Instances[0].Address().String() != "10.0.0.1:8080" {
		t.Errorf("Instances[0].Address() = %q, want %q", result.Instances[0].Address().String(), "10.0.0.1:8080")
	}
}

func TestResolver_Resolve_Empty(t *testing.T) {
	mock := &registrymocks.Discoverer{Instances: []ereg.Instance{}}
	r := NewResolver(mock)

	_, err := r.Resolve(context.Background(), "echo")
	if err == nil {
		t.Error("expected error for empty instances, got nil")
	}
}

func TestResolver_Resolve_Error(t *testing.T) {
	mock := &registrymocks.Discoverer{Err: errors.New("nacos down")}
	r := NewResolver(mock)

	_, err := r.Resolve(context.Background(), "echo")
	if err == nil {
		t.Error("expected error, got nil")
	}
}

func TestResolver_Name(t *testing.T) {
	mock := &registrymocks.Discoverer{}
	r := NewResolver(mock)

	if r.Name() != "ekit" {
		t.Errorf("Name() = %q, want %q", r.Name(), "ekit")
	}
}

func TestToInstance(t *testing.T) {
	tests := []struct {
		name          string
		info          *hregistry.Info
		defaultWeight int
		wantService   string
		wantIP        string
		wantPort      int
		wantWeight    float64
		wantErr       bool
	}{
		{
			name:          "normal",
			info:          &hregistry.Info{ServiceName: "svc", Addr: &net.TCPAddr{IP: net.ParseIP("1.2.3.4"), Port: 9090}, Weight: 20},
			defaultWeight: 10,
			wantService:   "svc",
			wantIP:        "1.2.3.4",
			wantPort:      9090,
			wantWeight:    20,
		},
		{
			name:          "zero weight uses default",
			info:          &hregistry.Info{ServiceName: "svc", Addr: &net.TCPAddr{IP: net.ParseIP("1.2.3.4"), Port: 9090}, Weight: 0},
			defaultWeight: 30,
			wantService:   "svc",
			wantIP:        "1.2.3.4",
			wantPort:      9090,
			wantWeight:    30,
		},
		{
			name:    "nil info",
			info:    nil,
			wantErr: true,
		},
		{
			name:    "nil addr",
			info:    &hregistry.Info{ServiceName: "svc", Addr: nil},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inst, err := toInstance(tt.info, tt.defaultWeight, "")
			if (err != nil) != tt.wantErr {
				t.Fatalf("toInstance() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if inst.Service != tt.wantService {
				t.Errorf("Service = %q, want %q", inst.Service, tt.wantService)
			}
			if inst.IP != tt.wantIP {
				t.Errorf("IP = %q, want %q", inst.IP, tt.wantIP)
			}
			if inst.Port != tt.wantPort {
				t.Errorf("Port = %d, want %d", inst.Port, tt.wantPort)
			}
			if inst.Weight != tt.wantWeight {
				t.Errorf("Weight = %f, want %f", inst.Weight, tt.wantWeight)
			}
		})
	}
}

// ctxCapturingRegistrar 捕获 Register/Deregister 收到的 ctx——用于钉 #317：
// 接口层补的 WithTimeout(Background) 预算必须真正传到底层 Registrar。
type ctxCapturingRegistrar struct {
	regCtx     context.Context
	deregCtx   context.Context
	regCalls   int
	deregCalls int
}

func (c *ctxCapturingRegistrar) Register(ctx context.Context, _ ereg.Instance) error {
	c.regCalls++
	c.regCtx = ctx
	return nil
}

func (c *ctxCapturingRegistrar) Deregister(ctx context.Context, _ ereg.Instance) error {
	c.deregCalls++
	c.deregCtx = ctx
	return nil
}

// TestRegistry_Register_TimeoutBudget 钉 #317（kitex/kitex #191 的 hertz 孪生）：
// Register/Deregister 的 ctx 带缺省 3s 预算（defaultRegisterTimeout），不再是
// 无截止的 Background——注册中心不可达时最多阻塞预算时长，不拖死优雅关停。
func TestRegistry_Register_TimeoutBudget(t *testing.T) {
	creg := &ctxCapturingRegistrar{}
	r := NewRegistry(creg)

	info := &hregistry.Info{ServiceName: "budget-svc", Addr: &net.TCPAddr{IP: net.ParseIP("10.0.0.1"), Port: 8080}}
	if err := r.Register(info); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if err := r.Deregister(info); err != nil {
		t.Fatalf("Deregister() error = %v", err)
	}

	if creg.regCtx == nil {
		t.Fatal("Register must reach the registrar with a ctx")
	}
	if dl, ok := creg.regCtx.Deadline(); !ok || dl.Before(time.Now()) || time.Until(dl) > 4*time.Second {
		t.Errorf("Register ctx deadline not in (0, 3s+slack] window, dl = %v, ok = %v", dl, ok)
	}
	if creg.deregCtx == nil {
		t.Fatal("Deregister must reach the registrar with a ctx")
	}
	if dl, ok := creg.deregCtx.Deadline(); !ok || dl.Before(time.Now()) || time.Until(dl) > 4*time.Second {
		t.Errorf("Deregister ctx deadline not in (0, 3s+slack] window, dl = %v, ok = %v", dl, ok)
	}
}

// TestRegistryOptions_TimeoutFailFast #336 回归：预算选项 d<=0 构造期 panic
// （对齐 kitex #191/#212 口径——预算是护栏，非法值静默接受等于没护栏）。
// 薄壳化后选项集住单源 [nnsreg.RegisterCore]，直接对核心应用（不经
// NewRegistry 的前缀注入）。
func TestRegistryOptions_TimeoutFailFast(t *testing.T) {
	for name, opt := range map[string]RegistryOption{
		"WithRegisterTimeout":   WithRegisterTimeout(0),
		"WithDeregisterTimeout": WithDeregisterTimeout(-time.Second),
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatalf("%s(d<=0) 必须 panic（构造期 fail-fast）", name)
				}
			}()
			opt(nnsreg.NewRegisterCore(&registrymocks.Registrar{}))
		})
	}
}

// TestRegistryOptions_TimeoutPanicPrefix 前缀注入契约（Lane-3 中#4）：经
// [NewRegistry] 构造（领域前缀 "hertz registry: " 前置注入）时，预算选项
// panic 文案与历史逐字一致——直连消费方错误形态零变化的运行期钉子。
func TestRegistryOptions_TimeoutPanicPrefix(t *testing.T) {
	defer func() {
		p := recover()
		msg, ok := p.(string)
		if !ok || !strings.HasPrefix(msg, "hertz registry: WithRegisterTimeout requires d > 0, got ") {
			t.Errorf("panic = %v, want historical hertz-prefix text", p)
		}
	}()
	NewRegistry(&registrymocks.Registrar{}, WithRegisterTimeout(0))
}

// TestRegistry_DefaultServiceNameFallback #336 回归：Info.ServiceName 空串时
// 用 WithDefaultServiceName 兜底；不设置时保持 fail-closed（报 service name
// is empty）。
func TestRegistry_DefaultServiceNameFallback(t *testing.T) {
	// 兜底生效：注册成功且实例带上兜底名。
	mock := &registrymocks.Registrar{}
	r := NewRegistry(mock, WithDefaultServiceName("fallback-svc"))
	fallbackAddr := &net.TCPAddr{IP: net.ParseIP("10.0.0.1"), Port: 8080}
	if err := r.Register(&hregistry.Info{Addr: fallbackAddr}); err != nil {
		t.Fatalf("空 ServiceName + 兜底名应注册成功: %v", err)
	}
	if got := mock.Registered[0].Service; got != "fallback-svc" {
		t.Fatalf("ServiceName = %q, want fallback-svc", got)
	}
	// fail-closed 保留：无兜底时空名硬报。
	r2 := NewRegistry(&registrymocks.Registrar{})
	if err := r2.Register(&hregistry.Info{Addr: fallbackAddr}); err == nil {
		t.Fatal("空 ServiceName 无兜底必须报错（fail-closed 保留）")
	}
}
