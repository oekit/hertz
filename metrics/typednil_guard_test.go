package metrics

import (
	"strings"
	"testing"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"github.com/prometheus/client_golang/prometheus"
)

// TestGathererGuards_TypedNilPanicsLikeUntypedNil 回归 #581：gatherer 守卫
// 必须同时挡住 typed-nil（(*prometheus.Registry)(nil) 装箱进接口后恒 != nil），
// 构造期 fail-fast 且 panic 文案与无类型 nil 逐字一致——绝不让 nil 解引用
// 推迟到首个 /metrics 抓取请求。MetricsHandlerFor 与 WithExtraGatherers
// 同函数族同一判据。
func TestGathererGuards_TypedNilPanicsLikeUntypedNil(t *testing.T) {
	var typedNil *prometheus.Registry
	tests := []struct {
		name    string
		call    func()
		wantMsg string
	}{
		{
			name:    "MetricsHandlerFor untyped nil",
			call:    func() { _ = MetricsHandlerFor(nil) },
			wantMsg: "hertz/metrics: MetricsHandlerFor requires non-nil gatherer",
		},
		{
			name:    "MetricsHandlerFor typed-nil registry",
			call:    func() { _ = MetricsHandlerFor(typedNil) },
			wantMsg: "hertz/metrics: MetricsHandlerFor requires non-nil gatherer",
		},
		{
			name:    "WithExtraGatherers untyped nil",
			call:    func() { _ = MetricsHandler(WithExtraGatherers(nil)) },
			wantMsg: "hertz/metrics: WithExtraGatherers requires non-nil gatherer",
		},
		{
			name:    "WithExtraGatherers typed-nil registry",
			call:    func() { _ = MetricsHandler(WithExtraGatherers(typedNil)) },
			wantMsg: "hertz/metrics: WithExtraGatherers requires non-nil gatherer",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				r := recover()
				if r == nil {
					t.Fatal("construction must panic fail-fast for nil gatherer; returned a handler instead")
				}
				msg, ok := r.(string)
				if !ok || msg != tc.wantMsg {
					t.Errorf("panic = %v, want %q", r, tc.wantMsg)
				}
			}()
			tc.call()
		})
	}
}

// TestPromHandlerFor_TypedNilReturnsNil 钉住包内公共落点 promHandlerFor 也用
// 同一判据：typed-nil 不得被缓存成 handler（否则守卫失效后无二道拦截）。
func TestPromHandlerFor_TypedNilReturnsNil(t *testing.T) {
	var typedNil *prometheus.Registry
	if h := promHandlerFor(typedNil); h != nil {
		t.Errorf("promHandlerFor(typed-nil registry) = %v, want nil", h)
	}
}

// TestMetricsHandlerFor_RealRegistryControl 对照：真实 registry 实例仍正常
// 构造并返回 200 + 指标（typed-nil 守卫不得误伤正常值）。
func TestMetricsHandlerFor_RealRegistryControl(t *testing.T) {
	reg := prometheus.NewRegistry()
	reg.MustRegister(prometheus.NewCounter(prometheus.CounterOpts{
		Name: "typednil_guard_control_total",
		Help: "control metric for #581 typed-nil guard test",
	}))

	h := server.New(
		server.WithHostPorts("127.0.0.1:0"),
		server.WithDisablePrintRoute(true),
	)
	h.GET("/metrics", MetricsHandlerFor(reg))

	resp := ut.PerformRequest(h.Engine, consts.MethodGet, "/metrics", nil).Result()
	if resp.StatusCode() != consts.StatusOK {
		t.Fatalf("GET /metrics status = %d, want 200", resp.StatusCode())
	}
	if body := string(resp.Body()); !strings.Contains(body, "typednil_guard_control_total") {
		t.Errorf("body missing control metric, got:\n%s", body)
	}
}
