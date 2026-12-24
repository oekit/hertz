package metrics

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/test/assert"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/protocol"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	dto "github.com/prometheus/client_model/go"

	"github.com/oekit/metrics"
)

// TestPromHandlerFor_CachesPerGatherer 钉住：同一 Gatherer 只建一次
// promhttp handler（此前 MetricsHandlerFor 每次调用都新建，无缓存），
// 且不同 Gatherer 的 handler 各取各的指标（缓存不得串味）。
func TestPromHandlerFor_CachesPerGatherer(t *testing.T) {
	regA := prometheus.NewRegistry()
	regB := prometheus.NewRegistry()
	counter := prometheus.NewCounter(prometheus.CounterOpts{Name: "test_a_total", Help: "h"})
	regA.MustRegister(counter)

	hA := promHandlerFor(regA)
	promHandlerFor(regA)

	// 缓存命中：同一 Gatherer 的 handler 已进缓存
	cached, ok := handlerCache.Load(regA)
	if !ok {
		t.Fatal("promhttp handler must be cached per gatherer")
	}
	if reflect.ValueOf(cached.(http.Handler)).Pointer() != reflect.ValueOf(hA).Pointer() {
		t.Error("cached handler must be the one returned to the caller")
	}

	// 行为级：A 的 handler 只暴露 A 的指标
	if body := serveMetrics(t, hA); !strings.Contains(body, "test_a_total") {
		t.Errorf("handler A must expose registry A metrics, got:\n%s", body)
	}
	// B 的 handler 不得暴露 A 的指标（缓存不得串味）
	hB := promHandlerFor(regB)
	if body := serveMetrics(t, hB); strings.Contains(body, "test_a_total") {
		t.Errorf("handler B must not expose registry A metrics, got:\n%s", body)
	}
}

// serveMetrics 用 promhttp handler 渲染一次 /metrics 文本。
func serveMetrics(t *testing.T, h http.Handler) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Body.String()
}

// TestHertzResponseWriter_NotFlusher 钉住：不再实现**假的** http.Flusher
// （promhttp.HandlerFor / HandlerForTransactional 全程不使用 http.Flusher；
// 声明 Flusher 却什么都不做，属假接口）。
func TestHertzResponseWriter_NotFlusher(t *testing.T) {
	c := app.NewContext(0)
	var w http.ResponseWriter = newHertzResponseWriter(c)
	if _, ok := w.(http.Flusher); ok {
		t.Error("hertzResponseWriter must not implement http.Flusher (fake flusher)")
	}
}

func TestMetricsHandler_GzipNegotiation(t *testing.T) {
	metrics.Init("metrics-test") // 注册 Go/Process 采集器，保证 registry 非空

	h := server.New(server.WithHostPorts("127.0.0.1:0"))
	h.GET("/metrics", MetricsHandler())

	// 携带 Accept-Encoding: gzip 的客户端应收到压缩响应，
	// 验证合成 http.Request 正确透传了内容协商头。
	resp := ut.PerformRequest(h.Engine, consts.MethodGet, "/metrics", nil,
		ut.Header{Key: "Accept-Encoding", Value: "gzip"},
	).Result()
	if resp.StatusCode() != consts.StatusOK {
		t.Fatalf("GET /metrics status = %d, want 200", resp.StatusCode())
	}
	if ce := string(resp.Header.Peek("Content-Encoding")); ce != "gzip" {
		t.Errorf("Content-Encoding = %q, want gzip (header not propagated?)", ce)
	}

	// 不携带 Accept-Encoding 时不应压缩。
	resp = ut.PerformRequest(h.Engine, consts.MethodGet, "/metrics", nil).Result()
	if resp.StatusCode() != consts.StatusOK {
		t.Fatalf("GET /metrics status = %d, want 200", resp.StatusCode())
	}
	if ce := string(resp.Header.Peek("Content-Encoding")); ce == "gzip" {
		t.Error("response unexpectedly gzipped without Accept-Encoding")
	}
	if len(resp.Body()) == 0 {
		t.Error("metrics body is empty")
	}
}

// --- #176 回归：多值响应头逐值保留（Set→首值 + Add 其余）；MetricsHandlerFor(nil)
// 构造期 fail-fast ---

// TestHertzResponseWriter_MultiValueHeadersPreserved 钉住：http.ResponseWriter
// 契约允许 Header().Add 同名多值（Vary / Cache-Control / Set-Cookie），倒进
// hertz 响应头时不得被 Set 逐值覆盖成一个。
func TestHertzResponseWriter_MultiValueHeadersPreserved(t *testing.T) {
	c := app.NewContext(0)
	w := newHertzResponseWriter(c)
	w.Header().Add("Vary", "Accept-Encoding")
	w.Header().Add("Vary", "Accept")
	w.Header().Add("Cache-Control", "no-store")
	w.Header().Add("Cache-Control", "no-cache")
	w.Header().Add("Cache-Control", "must-revalidate")
	_, _ = w.Write([]byte("x"))

	assert.DeepEqual(t, []string{"Accept-Encoding", "Accept"}, c.Response.Header.GetAll("Vary"))
	assert.DeepEqual(t, []string{"no-store", "no-cache", "must-revalidate"}, c.Response.Header.GetAll("Cache-Control"))
}

// TestHertzResponseWriter_FirstValueSetRestAdd 钉住语义口径：首个值用 Set
// （覆盖 hertz 侧已有同名头），其余 Add——hertz 侧预置的同名头不得残留叠放。
func TestHertzResponseWriter_FirstValueSetRestAdd(t *testing.T) {
	c := app.NewContext(0)
	c.Response.Header.Set("X-Preexisting", "stale")
	w := newHertzResponseWriter(c)
	w.Header().Add("X-Preexisting", "fresh-1")
	w.Header().Add("X-Preexisting", "fresh-2")
	_, _ = w.Write(nil)

	assert.DeepEqual(t, []string{"fresh-1", "fresh-2"}, c.Response.Header.GetAll("X-Preexisting"))
}

// TestHertzResponseWriter_FlushHeadersIdempotent written 后再 Write 不得重复倒头
// （多值头尤其会翻倍）。
func TestHertzResponseWriter_FlushHeadersIdempotent(t *testing.T) {
	c := app.NewContext(0)
	w := newHertzResponseWriter(c)
	w.Header().Add("Vary", "Accept-Encoding")
	w.Header().Add("Vary", "Accept")
	_, _ = w.Write([]byte("x"))
	w.flushHeaders()

	assert.DeepEqual(t, []string{"Accept-Encoding", "Accept"}, c.Response.Header.GetAll("Vary"))
}

// TestMetricsHandlerFor_NilGathererPanics 钉住：nil Gatherer 属构造期配置错误，
// 构造即 panic（fail-fast）——绝不返回一个「每个请求都 nil 解引用 panic」的
// handler（本仓 nns.NewRegistry 同一口径）。
func TestMetricsHandlerFor_NilGathererPanics(t *testing.T) {
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("MetricsHandlerFor(nil) must panic at construction time")
		}
		msg, ok := r.(string)
		if !ok || !strings.Contains(msg, "non-nil gatherer") {
			t.Errorf("panic value = %v, want message mentioning non-nil gatherer", r)
		}
	}()
	_ = MetricsHandlerFor(nil)
}

// TestMetricsHandler_OpenMetricsNegotiation 回归 #228：带 Accept:
// application/openmetrics-text 的客户端必须拿到 OpenMetrics 格式（Content-Type
// 匹配 + body 以 # EOF 收尾）——此前 HandlerOpts 没开 EnableOpenMetrics，
// promhttp 可用格式集合里根本没有 OpenMetrics，一律静默回退 text/plain。
func TestMetricsHandler_OpenMetricsNegotiation(t *testing.T) {
	metrics.Init("metrics-openmetrics-test")

	h := server.New(server.WithHostPorts("127.0.0.1:0"))
	h.GET("/metrics", MetricsHandler())

	resp := ut.PerformRequest(h.Engine, consts.MethodGet, "/metrics", nil,
		ut.Header{Key: "Accept", Value: "application/openmetrics-text; version=1.0.0; charset=utf-8"},
	).Result()
	if resp.StatusCode() != consts.StatusOK {
		t.Fatalf("GET /metrics status = %d, want 200", resp.StatusCode())
	}
	ct := string(resp.Header.Peek("Content-Type"))
	if !strings.Contains(ct, "application/openmetrics-text") {
		t.Errorf("Content-Type = %q, want application/openmetrics-text (EnableOpenMetrics must be on, #228)", ct)
	}
	if body := strings.TrimSpace(string(resp.Body())); !strings.HasSuffix(body, "# EOF") {
		t.Errorf("body must end with the OpenMetrics '# EOF' terminator, got ...%q", body[max(0, len(body)-40):])
	}

	// 对照：普通 text 客户端不受影响，仍拿 text/plain。
	resp = ut.PerformRequest(h.Engine, consts.MethodGet, "/metrics", nil,
		ut.Header{Key: "Accept", Value: "text/plain"},
	).Result()
	if ct := string(resp.Header.Peek("Content-Type")); !strings.Contains(ct, "text/plain") {
		t.Errorf("plain Accept: Content-Type = %q, want text/plain", ct)
	}
}

// --- #298 回归：便捷入口可接入外部 Gatherer（promauto/第三方默认注册面可见） ---

// withDuplicateWarnSpy 换装 warnDuplicateMetricFamily 为计数桩并返回计数指针。
func withDuplicateWarnSpy(t *testing.T) *int {
	t.Helper()
	count := 0
	orig := warnDuplicateMetricFamily
	warnDuplicateMetricFamily = func(string) { count++ }
	t.Cleanup(func() { warnDuplicateMetricFamily = orig })
	return &count
}

// promautoProbeOnce 保证 promauto 探针只注册一次（-count>1 重跑同一进程时
// 重复注册会 panic，DefaultRegisterer 不幂等）。
var promautoProbeOnce sync.Once

// registerPromautoProbe 用 promauto 在 prometheus.DefaultRegisterer 上注册
// 一个唯一命名的探针 counter（#298 现象复现面）。
func registerPromautoProbe() {
	promautoProbeOnce.Do(func() {
		promauto.NewCounter(prometheus.CounterOpts{
			Name: "hertz_metrics_promauto_probe_total",
			Help: "promauto counter registered on the default registerer",
		}).Inc()
	})
}

// TestMetricsHandler_WithExtraGatherers_PromautoVisible 验收判据（#298）：
// promauto.NewCounter 声明的指标经便捷入口抓 /metrics 必须出现。
//
// 同时覆盖同名冲突：默认 registry 与 metrics.Registry 都带 go_* / process_*
// family，聚合时必须去重（否则 prometheus.Gatherers 的合并错误会让整页
// 500），且每个同名 family 告警一次（不静默）。
func TestMetricsHandler_WithExtraGatherers_PromautoVisible(t *testing.T) {
	registerPromautoProbe()
	metrics.Init("metrics-extra-gatherer-test") // 确保 metrics.Registry 里有 go/process
	warns := withDuplicateWarnSpy(t)

	h := server.New(server.WithHostPorts("127.0.0.1:0"))
	InitAndRegister("metrics-extra-gatherer-test", h, WithExtraGatherers(prometheus.DefaultGatherer))

	resp := ut.PerformRequest(h.Engine, consts.MethodGet, "/metrics", nil).Result()
	if resp.StatusCode() != consts.StatusOK {
		t.Fatalf("GET /metrics status = %d, want 200 (duplicate go_*/process_* families must be deduped); body:\n%s",
			resp.StatusCode(), resp.Body())
	}
	body := string(resp.Body())
	if !strings.Contains(body, "hertz_metrics_promauto_probe_total") {
		t.Error("promauto counter from prometheus.DefaultRegisterer must be visible via WithExtraGatherers")
	}
	if !strings.Contains(body, "go_goroutines") {
		t.Error("oekit metrics.Registry metrics must still be present in the merged output")
	}
	if *warns == 0 {
		t.Error("duplicate metric families across gatherers must be reported via WARN, not skipped silently")
	}
}

// TestMetricsHandler_DefaultScope 钉住 #515 口径翻转：不带 WithExtraGatherers
// 时缺省抓取面 = metrics.Registry ∪ prometheus.DefaultGatherer——promauto
// counter 不再静默缺席；go_*/process_* 同名整族静默去重（quiet，结构性合并
// 不告警），重复抓取也不得出现任何 duplicate WARN。
func TestMetricsHandler_DefaultScope(t *testing.T) {
	registerPromautoProbe()
	metrics.Init("metrics-default-scope-test")
	warns := withDuplicateWarnSpy(t)

	h := server.New(server.WithHostPorts("127.0.0.1:0"))
	h.GET("/metrics", MetricsHandler())

	for attempt := range 2 {
		resp := ut.PerformRequest(h.Engine, consts.MethodGet, "/metrics", nil).Result()
		if resp.StatusCode() != consts.StatusOK {
			t.Fatalf("GET /metrics status = %d, want 200 (duplicate go_*/process_* families must be quietly deduped); body:\n%s",
				resp.StatusCode(), resp.Body())
		}
		body := string(resp.Body())
		if !strings.Contains(body, "hertz_metrics_promauto_probe_total") {
			t.Errorf("attempt %d: default-registry collectors must be visible on the default path (#515)", attempt)
		}
		if !strings.Contains(body, "go_goroutines") {
			t.Errorf("attempt %d: oekit metrics.Registry metrics must still be present", attempt)
		}
	}
	if *warns != 0 {
		t.Errorf("default-path duplicate families must be quietly deduped, got %d warnings", *warns)
	}
}

// TestUnionGatherer_DedupesSameNameFamilies 钉住合并语义：同名 family 以
// 主 Gatherer 为准整族跳过额外副本，额外 Gatherer 独有的 family 保留；
// 去重不产生错误，且每个同名 family 只告警一次（重复抓取不刷日志）。
func TestUnionGatherer_DedupesSameNameFamilies(t *testing.T) {
	regA := prometheus.NewRegistry()
	regB := prometheus.NewRegistry()
	regA.MustRegister(prometheus.NewCounterFunc(
		prometheus.CounterOpts{Name: "hertz_union_primary_total", Help: "primary"},
		func() float64 { return 1 }))
	regB.MustRegister(prometheus.NewCounterFunc(
		prometheus.CounterOpts{Name: "hertz_union_primary_total", Help: "primary"},
		func() float64 { return 2 }))
	regB.MustRegister(prometheus.NewCounterFunc(
		prometheus.CounterOpts{Name: "hertz_union_extra_total", Help: "extra"},
		func() float64 { return 3 }))

	warns := withDuplicateWarnSpy(t)
	g := &unionGatherer{primary: regA, extras: []prometheus.Gatherer{regB}}

	for attempt := range 2 {
		mfs, err := g.Gather()
		if err != nil {
			t.Fatalf("Gather (attempt %d): %v", attempt, err)
		}
		counts := make(map[string]int, len(mfs))
		for _, mf := range mfs {
			counts[mf.GetName()]++
		}
		if counts["hertz_union_primary_total"] != 1 {
			t.Errorf("attempt %d: primary family count = %d, want 1 (extra duplicate dropped)",
				attempt, counts["hertz_union_primary_total"])
		}
		if counts["hertz_union_extra_total"] != 1 {
			t.Errorf("attempt %d: extra-only family must be preserved, count = %d",
				attempt, counts["hertz_union_extra_total"])
		}
	}
	if *warns != 1 {
		t.Errorf("warn count = %d, want 1 (once per duplicate family name across scrapes)", *warns)
	}
}

// failingGatherer 用于钉住额外 Gatherer 的抓取错误不被吞掉。
type failingGatherer struct{ err error }

func (g failingGatherer) Gather() ([]*dto.MetricFamily, error) { return nil, g.err }

// TestUnionGatherer_PropagatesExtraErrors 额外 Gatherer 的错误必须进入返回
// 的 MultiError（由 promhttp 以 500 + 错误日志呈现），不能被去重逻辑吞掉。
func TestUnionGatherer_PropagatesExtraErrors(t *testing.T) {
	boom := errors.New("boom")
	g := &unionGatherer{
		primary: prometheus.NewRegistry(),
		extras:  []prometheus.Gatherer{failingGatherer{err: boom}},
	}
	_, err := g.Gather()
	if !errors.Is(err, boom) {
		t.Fatalf("Gather error = %v, want wrapping %v", err, boom)
	}
}

// TestWithExtraGatherers_NilPanics nil Gatherer 属构造期配置错误，构造即
// panic（fail-fast，与 MetricsHandlerFor(nil) 同口径）。
func TestWithExtraGatherers_NilPanics(t *testing.T) {
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("WithExtraGatherers(nil) must panic at construction time")
		}
		msg, ok := r.(string)
		if !ok || !strings.Contains(msg, "non-nil gatherer") {
			t.Errorf("panic value = %v, want message mentioning non-nil gatherer", r)
		}
	}()
	_ = MetricsHandler(WithExtraGatherers(nil))
}

// TestForwardRequestHeaders 全量请求头透传回归：此前只带 Accept-Encoding/
// Accept 两个白名单头——promhttp 的协商按整头集合判定。多值头逐值保留
// （与响应侧 #176 同纪律）；hertz 侧 Host/ContentLength 等伪头由 VisitAll
// 的真实头集合决定（ut 构造的请求只有显式设置的头）。
func TestForwardRequestHeaders(t *testing.T) {
	req := http.Request{Header: make(http.Header)} // 与桥内 NewRequestWithContext 的初始化同态
	r := protocol.AcquireRequest()
	defer protocol.ReleaseRequest(r)
	r.SetRequestURI("/metrics")
	r.Header.Set("Accept-Encoding", "gzip")
	r.Header.Set("Accept", "application/openmetrics-text")
	r.Header.Set("X-Probe", "one")
	r.Header.Set("X-Probe-2", "two")

	forwardRequestHeaders(&req, r)

	if got := req.Header.Get("Accept-Encoding"); got != "gzip" {
		t.Errorf("Accept-Encoding = %q, want gzip", got)
	}
	if got := req.Header.Get("Accept"); got != "application/openmetrics-text" {
		t.Errorf("Accept = %q", got)
	}
	if got := req.Header.Get("X-Probe"); got != "one" {
		t.Errorf("X-Probe = %q, want one", got)
	}
	if got := req.Header.Get("X-Probe-2"); got != "two" {
		t.Errorf("X-Probe-2 = %q, want two", got)
	}
}
