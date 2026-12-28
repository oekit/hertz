package clientip

import (
	"context"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/client"
	"github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/test/mock"
	"github.com/cloudwego/hertz/pkg/protocol"
	"github.com/cloudwego/hertz/pkg/route"

	"github.com/oekit/pkg/convert"
)

// TestGetClientIP_NilContext 空上下文不 panic，返回空串。
func TestGetClientIP_NilContext(t *testing.T) {
	if got := GetClientIP(nil, nil); got != "" {
		t.Errorf("GetClientIP(nil) = %q, want empty string", got)
	}
	if got := GetClientIPWithDefaultProxies(nil); got != "" {
		t.Errorf("GetClientIPWithDefaultProxies(nil) = %q, want empty string", got)
	}
}

// TestGetClientIP_UntrustedPeerIgnoresProxyHeaders 直连方（对端不在可信网段内）
// 伪造的代理头一律不采信——这是采信口径的核心防线。
func TestGetClientIP_UntrustedPeerIgnoresProxyHeaders(t *testing.T) {
	c := app.NewContext(0)
	c.Request.Header.Set("X-Forwarded-For", "9.9.9.9, 1.2.3.4")
	c.Request.Header.Set("X-Real-IP", "8.8.8.8")

	// app.NewContext 造出的上下文没有连接，对端地址是 0.0.0.0:0 —— 不可信。
	if got := GetClientIP(c, nil); got != "0.0.0.0" {
		t.Errorf("GetClientIP(untrusted peer) = %q, want 0.0.0.0 (proxy headers must be ignored)", got)
	}
	if got := GetClientIP(c, []string{"10.0.0.0/8"}); got != "0.0.0.0" {
		t.Errorf("GetClientIP(untrusted peer) = %q, want 0.0.0.0 (proxy headers must be ignored)", got)
	}

	// 对端可信时才采信 XFF（且从右向左取第一个非可信 IP）。
	if got := GetClientIP(c, []string{"0.0.0.0/8"}); got != "1.2.3.4" {
		t.Errorf("GetClientIP(trusted peer) = %q, want 1.2.3.4 (rightmost non-trusted XFF)", got)
	}
}

// TestGetClientIP_MultilineXFF 钉住 #574：X-Forwarded-For 多条字段行（追加型
// 代理 Add 形态）必须按 RFC 9110 §5.3 合并为完整链再走右向左可信扫描，与
// 单行逗号分隔形态语义等价——此前 Header.Get 只读首条字段行，伪造的
// 9.9.9.9 胜出（真实客户端 6.6.6.6 丢失）。
func TestGetClientIP_MultilineXFF(t *testing.T) {
	c := app.NewContext(0)
	c.Request.Header.Add("X-Forwarded-For", "9.9.9.9")
	c.Request.Header.Add("X-Forwarded-For", "6.6.6.6")
	if n := len(c.Request.Header.GetAll("X-Forwarded-For")); n != 2 {
		t.Fatalf("test setup: XFF field lines = %d, want 2", n)
	}
	trusted := []string{"0.0.0.0/8"}

	if got := GetClientIP(c, trusted); got != "6.6.6.6" {
		t.Errorf("GetClientIP(multiline XFF) = %q, want 6.6.6.6 (full chain joined, rightmost non-trusted)", got)
	}
	if got := GetClientIPWithXRI(c, trusted); got != "6.6.6.6" {
		t.Errorf("GetClientIPWithXRI(multiline XFF) = %q, want 6.6.6.6", got)
	}
	set, err := convert.NewTrustedProxySet(trusted)
	if err != nil {
		t.Fatalf("NewTrustedProxySet: %v", err)
	}
	if got := GetClientIPWithSet(c, set); got != "6.6.6.6" {
		t.Errorf("GetClientIPWithSet(multiline XFF) = %q, want 6.6.6.6", got)
	}
	r, err := New(trusted)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := r.GetClientIP(c); got != "6.6.6.6" {
		t.Errorf("Resolver.GetClientIP(multiline XFF) = %q, want 6.6.6.6", got)
	}

	// 对照：单行逗号分隔形态与多条字段行语义等价（RFC 9110 §5.3）。
	single := app.NewContext(0)
	single.Request.Header.Set("X-Forwarded-For", "9.9.9.9, 6.6.6.6")
	if got := GetClientIP(single, trusted); got != "6.6.6.6" {
		t.Errorf("GetClientIP(single-line XFF) = %q, want 6.6.6.6", got)
	}
}

// startIPServer 启动一个回显客户端 IP 的测试服务器，返回地址与关闭函数。
// resolve 决定服务端用哪种口径解析客户端 IP。
func startIPServer(t *testing.T, resolve func(*app.RequestContext) string) (addr string, cleanup func()) {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	opt := config.NewOptions([]config.Option{})
	opt.Listener = ln
	engine := route.NewEngine(opt)
	engine.GET("/ip", func(ctx context.Context, c *app.RequestContext) {
		c.String(200, "%s", resolve(c))
	})
	go func() {
		_ = engine.Run()
	}()
	addr = ln.Addr().String()
	time.Sleep(30 * time.Millisecond)
	return addr, func() {
		_ = engine.Close()
		_ = ln.Close()
	}
}

// requestIP 向测试服务器发请求（可带 XFF / X-Real-IP 头），返回服务端解析出的 IP。
func requestIP(t *testing.T, addr, xff, xri string) string {
	t.Helper()
	c, err := client.NewClient()
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	req, resp := protocol.AcquireRequest(), protocol.AcquireResponse()
	defer func() {
		protocol.ReleaseRequest(req)
		protocol.ReleaseResponse(resp)
	}()
	req.SetRequestURI("http://" + addr + "/ip")
	req.SetMethod("GET")
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	if xri != "" {
		req.Header.Set("X-Real-IP", xri)
	}
	if err := c.Do(context.Background(), req, resp); err != nil {
		t.Fatalf("do request: %v", err)
	}
	return string(resp.Body())
}

// TestGetClientIP_RealRequest 真实请求路径：客户端来自 127.0.0.1（默认可信网段内），
// 服务端采信 XFF；伪造值在最左端时被忽略，取的是从右向左的第一个非可信 IP。
func TestGetClientIP_RealRequest(t *testing.T) {
	addr, cleanup := startIPServer(t, func(c *app.RequestContext) string {
		return GetClientIP(c, []string{"127.0.0.0/8"})
	})
	defer cleanup()

	if got := requestIP(t, addr, "9.9.9.9, 1.2.3.4, 127.0.0.1", ""); got != "1.2.3.4" {
		t.Errorf("clientip = %q, want 1.2.3.4 (rightmost non-trusted XFF; forged 9.9.9.9 ignored)", got)
	}
	// ⚠️ 默认形态**不采信 X-Real-IP**（pkg#106）：单跳头无法区分「代理写的」与
	// 「客户端自带的」，网关默认透传客户端自带的该头。
	if got := requestIP(t, addr, "", "5.6.7.8"); got != "127.0.0.1" {
		t.Errorf("clientip = %q, want 127.0.0.1 (X-Real-IP must not be trusted by default)", got)
	}
	if got := requestIP(t, addr, "", ""); got != "127.0.0.1" {
		t.Errorf("clientip = %q, want 127.0.0.1 (peer address, no proxy headers)", got)
	}
}

// TestGetClientIPWithXRI_RealRequest 显式开启后才采信 X-Real-IP。
func TestGetClientIPWithXRI_RealRequest(t *testing.T) {
	addr, cleanup := startIPServer(t, func(c *app.RequestContext) string {
		return GetClientIPWithXRI(c, []string{"127.0.0.0/8"})
	})
	defer cleanup()

	if got := requestIP(t, addr, "", "5.6.7.8"); got != "5.6.7.8" {
		t.Errorf("clientip = %q, want 5.6.7.8 (X-Real-IP honored when explicitly enabled)", got)
	}
	// XFF 优先于 X-Real-IP。
	if got := requestIP(t, addr, "1.2.3.4", "5.6.7.8"); got != "1.2.3.4" {
		t.Errorf("clientip = %q, want 1.2.3.4 (XFF wins over X-Real-IP)", got)
	}
}

// TestGetClientIP_NilContext 的 XRI 变体同样不 panic。
func TestGetClientIPWithXRI_NilContext(t *testing.T) {
	if got := GetClientIPWithXRI(nil, nil); got != "" {
		t.Errorf("GetClientIPWithXRI(nil) = %q, want empty string", got)
	}
	if got := GetClientIPWithDefaultProxiesAndXRI(nil); got != "" {
		t.Errorf("GetClientIPWithDefaultProxiesAndXRI(nil) = %q, want empty string", got)
	}
	if got := GetClientIPWithSet(nil, nil); got != "" {
		t.Errorf("GetClientIPWithSet(nil) = %q, want empty string", got)
	}
}

// TestGetClientIP_RealRequestUntrustedPeer 可信网段不含对端时，代理头一律不采信。
func TestGetClientIP_RealRequestUntrustedPeer(t *testing.T) {
	addr, cleanup := startIPServer(t, func(c *app.RequestContext) string {
		return GetClientIP(c, []string{"10.0.0.0/8"})
	})
	defer cleanup()

	if got := requestIP(t, addr, "9.9.9.9, 1.2.3.4", ""); got != "127.0.0.1" {
		t.Errorf("clientip = %q, want 127.0.0.1 (untrusted peer must not use proxy headers)", got)
	}
}

// TestGetClientIPWithDefaultProxies_RealRequest 默认可信网段含 127.0.0.0/8，
// 与 pkg/convert.DefaultTrustedProxies 的默认口径一致。
func TestGetClientIPWithDefaultProxies_RealRequest(t *testing.T) {
	addr, cleanup := startIPServer(t, GetClientIPWithDefaultProxies)
	defer cleanup()

	if got := requestIP(t, addr, "9.9.9.9, 1.2.3.4, 127.0.0.1", ""); got != "1.2.3.4" {
		t.Errorf("clientip = %q, want 1.2.3.4 (default trusted proxies include 127.0.0.0/8)", got)
	}
	if got := requestIP(t, addr, "", ""); got != "127.0.0.1" {
		t.Errorf("clientip = %q, want 127.0.0.1 (peer address, no proxy headers)", got)
	}
}

// --- #174 回归：默认变体按清单指纹缓存（每份清单只解析一次），非法条目 fail-fast ---
//
// 此前 GetClientIP / GetClientIPWithXRI 把 []string 直接转给
// convert.ResolveClientIP，后者每次调用都把整份清单 ParseCIDR 一遍
// （每请求热路径开销），且非法条目错误被吞掉（静默降级为「不信任任何代理头」）。

// resetProxyCaches 把包级清单缓存恢复为冷启动形态（空表 + 计数归零）。
// 缓存是进程级单例且只增不减（生产语义：启动期清单长期有效），但本包测试
// 对「首次解析 / 每份坏清单首次告警 / 身份首次收录 / 达到上限」有冷启动
// 断言——-count>1 时上一轮遗留的条目与已触发的 warnOnce 会让断言落空
// （首轮绿、后续轮红）。测试串行执行（本包无 t.Parallel），重置期间没有
// 并发调用；sync.Map.Clear 不复制已被使用的 Map。
func resetProxyCaches() {
	proxySetBuckets.Clear()
	proxySetCacheSize.Store(0)
	proxySetBucketCount.Store(0)
	proxySetByIdentity.Clear()
	proxySetIdentitySize.Store(0)
}

// cachedProxySetEntry 在内容缓存里纯查找清单对应的条目（不创建桶）；
// 未缓存返回 nil。缓存收录断言用——不能借 getOrCreateProxySetBucket，
// 它在 R10 修复后到上限即拒绝建桶。
func cachedProxySetEntry(proxies []string) *proxySetEntry {
	b, ok := proxySetBuckets.Load(proxyListHash(proxies))
	if !ok {
		return nil
	}
	return lookupProxySetEntry(b.(*proxySetBucket), proxies)
}

// warnCounter 是 warnBadProxyList 的测试替身：计数 + 换装/还原。
func withWarnSpy(t *testing.T) *int {
	t.Helper()
	resetProxyCaches() // 坏清单条目按内容缓存 + warnOnce 挂在条目上：跨轮复用会让计数为 0
	count := 0
	orig := warnBadProxyList
	warnBadProxyList = func(error) { count++ }
	t.Cleanup(func() { warnBadProxyList = orig })
	return &count
}

// TestGetClientIP_InvalidEntryFailsClosed 回归 #224：清单含非法条目时包级
// 函数 fail-closed（不信任任何代理头，回退对端地址）+ 每份坏清单只告警一次，
// **不 panic**——此前 panic 落在请求热路径：Recovery 缺失时冲垮连接、存在时
// 每请求 500 + panic 栈噪声。
func TestGetClientIP_InvalidEntryFailsClosed(t *testing.T) {
	warns := withWarnSpy(t)

	c := app.NewContext(0)
	c.Request.Header.Set("X-Forwarded-For", "9.9.9.9")

	// 同一坏清单重复调用（不同切片实例，走内容指纹缓存）：恒 fail-closed，
	// 行为一致且不 panic。
	for range 3 {
		if got := GetClientIP(c, []string{"10.0.0.0/8", "not-a-cidr"}); got != "0.0.0.0" {
			t.Fatalf("invalid list must fail closed (peer address), got %q", got)
		}
	}
	// 同一份坏清单只告警一次（错误缓存 + warnOnce）。
	if *warns != 1 {
		t.Errorf("warn count = %d, want 1 (one warn per distinct bad list)", *warns)
	}

	// 另一份坏清单（不同内容）是独立条目，各自告警一次。
	if got := GetClientIP(c, []string{"203.0.113.5/33"}); got != "0.0.0.0" {
		t.Fatalf("invalid list must fail closed, got %q", got)
	}
	if *warns != 2 {
		t.Errorf("warn count = %d, want 2 (one per distinct bad list)", *warns)
	}
}

// TestGetClientIPWithXRI_InvalidEntryFailsClosed XRI 变体同样 fail-closed
// （不 panic），且错误经 warnBadProxyList 可观测。
func TestGetClientIPWithXRI_InvalidEntryFailsClosed(t *testing.T) {
	warns := withWarnSpy(t)

	c := app.NewContext(0)
	c.Request.Header.Set("X-Forwarded-For", "9.9.9.9")
	c.Request.Header.Set("X-Real-IP", "8.8.8.8")
	// 注意用独立内容的坏清单：坏清单条目按内容缓存、warnOnce 挂在条目上，
	// 与其他测试复用同一内容会共享告警计数。
	if got := GetClientIPWithXRI(c, []string{"198.51.100.999/24"}); got != "0.0.0.0" {
		t.Fatalf("invalid list must fail closed (peer address), got %q", got)
	}
	if *warns != 1 {
		t.Errorf("warn count = %d, want 1", *warns)
	}
}

// TestTrustedProxySetFor_IdentityFastPath 回归 #237：同一底层数组的清单逐请求
// 传入（启动期配置的标准形态）走 O(1) 身份快路径——同一集合指针复用，且身份
// 缓存已收录；内容一致但不同底层数组的清单退到内容指纹路径，结果一致。
func TestTrustedProxySetFor_IdentityFastPath(t *testing.T) {
	resetProxyCaches() // 上一轮的 CacheLimit 用例可能已把身份缓存填满（超限不再收录）
	list := []string{"10.0.0.0/8", "192.168.0.0/16"}

	first := trustedProxySetFor(list)
	second := trustedProxySetFor(list)
	if first == nil || first != second {
		t.Fatal("same backing array must reuse the cached set (identity fast path)")
	}
	k, _ := identityKeyOf(list)
	if _, ok := proxySetByIdentity.Load(k); !ok {
		t.Error("identity cache must record the list identity")
	}

	// 不同底层数组、内容一致：身份未命中 → 内容指纹命中，同一集合。
	fresh := []string{"10.0.0.0/8", "192.168.0.0/16"}
	if got := trustedProxySetFor(fresh); got != first {
		t.Error("equal-content list must resolve to the same cached set")
	}
}

// TestGetClientIPWithDefaultProxies_IdentityCached 回归 #237 附带项：默认清单
// 是包内单一副本，逐请求调用稳定命中身份快路径（不再每请求拷贝一份清单）。
func TestGetClientIPWithDefaultProxies_IdentityCached(t *testing.T) {
	resetProxyCaches() // 缓存满额时身份收录会被跳过，冷启动才能钉住「首次收录」
	c := app.NewContext(0)
	for range 3 {
		if got := GetClientIPWithDefaultProxies(c); got != "0.0.0.0" {
			t.Fatalf("default proxies resolve = %q, want 0.0.0.0", got)
		}
	}
	k, ok := identityKeyOf(defaultTrustedProxiesList)
	if !ok {
		t.Fatal("default list must be non-empty")
	}
	if _, ok := proxySetByIdentity.Load(k); !ok {
		t.Error("default list must be identity-cached (single package-owned copy)")
	}
}

// BenchmarkTrustedProxySetFor_Scaling 钉住「清单形态 vs 预解析形态」的差额
// （#237）：身份快路径命中后应与预解析形态同量级（不再随清单长度线性增长）。
func BenchmarkTrustedProxySetFor_Scaling(b *testing.B) {
	sizes := []int{1, 10, 100, 1000}
	for _, n := range sizes {
		list := make([]string, n)
		for i := range n {
			list[i] = fmt.Sprintf("10.%d.%d.0/24", (i>>8)&0xff, i&0xff)
		}
		set, err := convert.NewTrustedProxySet(list)
		if err != nil {
			b.Fatalf("parse: %v", err)
		}
		b.Run(fmt.Sprintf("list-%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = trustedProxySetFor(list)
			}
		})
		b.Run(fmt.Sprintf("set-%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = set
			}
		})
	}
}

// TestGetClientIPWithDefaultProxies_Valid 内置默认清单必须可解析（否则默认
// 变体在修复后每次调用都 panic）。
func TestGetClientIPWithDefaultProxies_Valid(t *testing.T) {
	c := app.NewContext(0)
	if got := GetClientIPWithDefaultProxies(c); got != "0.0.0.0" {
		t.Errorf("GetClientIPWithDefaultProxies = %q, want 0.0.0.0", got)
	}
}

// TestGetClientIP_SemanticsAlignedWithWithSet 清单变体（缓存形态）与预构造变体
// 的采信语义必须逐条对齐（含 XFF 从右向左扫描、非法段跳过、整链可信回退最左端、
// 空清单只认对端）。
func TestGetClientIP_SemanticsAlignedWithWithSet(t *testing.T) {
	c := app.NewContext(0)
	c.Request.Header.Set("X-Forwarded-For", "9.9.9.9, 1.2.3.4, 10.0.0.7")
	c.Request.Header.Set("X-Real-IP", "8.8.8.8")

	lists := [][]string{
		nil,
		{},
		{"10.0.0.0/8"},
		{"0.0.0.0/8"},
		{"10.0.0.0/8", "0.0.0.0/0"},
		{"203.0.113.5"}, // 裸 IP 归一为单主机网段
	}
	for _, list := range lists {
		set, err := convert.NewTrustedProxySet(list)
		if err != nil {
			t.Fatalf("NewTrustedProxySet(%v): %v", list, err)
		}
		want := GetClientIPWithSet(c, set)
		if got := GetClientIP(c, list); got != want {
			t.Errorf("GetClientIP(%v) = %q, want %q (aligned with GetClientIPWithSet)", list, got, want)
		}
		// XRI 变体与 convert 的 WithSetAndXRI 对齐。
		wantXRI := convert.ResolveClientIPWithSetAndXRI(
			remoteAddr(c), c.Request.Header.Get("X-Forwarded-For"),
			c.Request.Header.Get("X-Real-IP"), set)
		if got := GetClientIPWithXRI(c, list); got != wantXRI {
			t.Errorf("GetClientIPWithXRI(%v) = %q, want %q", list, got, wantXRI)
		}
	}

	// 语义钉：对端可信时 XFF 从右向左取第一个非可信 IP。
	if got := GetClientIP(c, []string{"0.0.0.0/0"}); got != "9.9.9.9" {
		t.Errorf("all-trusted XFF = %q, want 9.9.9.9 (leftmost original client)", got)
	}
	// 对端（0.0.0.0）可信、10.0.0.7 可信（10/8）⇒ 取 1.2.3.4（右起第一个非可信）。
	if got := GetClientIP(c, []string{"10.0.0.0/8", "0.0.0.0/32"}); got != "1.2.3.4" {
		t.Errorf("partial trusted = %q, want 1.2.3.4 (rightmost non-trusted)", got)
	}
}

// TestTrustedProxySetFor_CachesByContent 同一份清单只解析一次；清单变更
// （内容变化）即刻可见——缓存的键是清单内容，不是「第一次见到的清单」。
func TestTrustedProxySetFor_CachesByContent(t *testing.T) {
	resetProxyCaches() // 缓存满额时新条目不再入库，冷启动才能验证「解析一次 + 内容命中」
	listA := []string{"10.0.0.0/8"}
	listB := []string{"10.0.0.0/8", "0.0.0.0/32"} // 追加对端（0.0.0.0）网段

	setA1 := trustedProxySetFor(listA)
	setA2 := trustedProxySetFor(listA)
	if setA1 != setA2 {
		t.Error("same list must reuse the cached set (pointer identity)")
	}
	if e := cachedProxySetEntry(listA); e == nil || e.err != nil {
		t.Error("list A must be cached")
	}

	// 调用方事后改写自己的切片，不得污染缓存判定（缓存键持深拷贝）。
	mutated := []string{"10.0.0.0/8"}
	if trustedProxySetFor(mutated) != setA1 {
		t.Error("equal-content list must hit the cache")
	}
	mutated[0] = "bogus-not-a-cidr"
	if trustedProxySetFor([]string{"10.0.0.0/8"}) != setA1 {
		t.Error("cache must hold its own deep copy (caller slice mutation must not corrupt it)")
	}

	// 清单变更即刻可见：对端 0.0.0.0 在 A 下不可信（XFF 不采信）、在 B 下可信
	// （XFF 从右向左取第一个非可信 IP）。
	c := app.NewContext(0)
	c.Request.Header.Set("X-Forwarded-For", "1.2.3.4")
	if got := GetClientIP(c, listA); got != "0.0.0.0" {
		t.Errorf("listA: clientip = %q, want 0.0.0.0 (peer untrusted, XFF ignored)", got)
	}
	if got := GetClientIP(c, listB); got != "1.2.3.4" {
		t.Errorf("listB: clientip = %q, want 1.2.3.4 (peer trusted, XFF honored)", got)
	}
}

// TestTrustedProxySetFor_Concurrent 并发调用（不同清单）结果恒正确——缓存
// 读写必须并发安全（-race 下验证）。
func TestTrustedProxySetFor_Concurrent(t *testing.T) {
	lists := [][]string{
		{"10.0.0.0/8"},
		{"0.0.0.0/0"},
		{"172.16.0.0/12", "192.168.0.0/16"},
	}
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			list := lists[i%len(lists)]
			c := app.NewContext(0)
			c.Request.Header.Set("X-Forwarded-For", "1.2.3.4")
			_ = GetClientIPWithXRI(c, list)
			// 重复调用必须命中缓存且结果一致。
			first := GetClientIP(c, list)
			second := GetClientIP(c, list)
			if first != second {
				t.Errorf("inconsistent result across cache hits: %q vs %q", first, second)
			}
		}(i)
	}
	wg.Wait()
}

// TestTrustedProxySetFor_CacheLimit 缓存条目达到上限后退化为逐请求解析
// （正确性不变），防御病态用法打爆内存。
func TestTrustedProxySetFor_CacheLimit(t *testing.T) {
	// 冷启动：每轮都必须真实走到「填满上限 → 后续条目不入库」路径；
	// 不清空时 -count>1 的后续轮次计数已在上限，循环直接跳过、断言失去覆盖。
	resetProxyCaches()
	// 先把缓存填满（一条 entry 一个极小清单，解析成本可忽略）。
	for i := 0; proxySetCacheSize.Load() < proxySetCacheLimit; i++ {
		_ = trustedProxySetFor([]string{fmt.Sprintf("10.%d.%d.%d/32", (i>>16)&0xff, (i>>8)&0xff, i&0xff)})
	}
	// 上限之后的清单不再入缓存，但仍解析正确。
	list := []string{"203.0.113.0/24"}
	_ = trustedProxySetFor(list)
	if e := cachedProxySetEntry(list); e != nil {
		t.Error("entries beyond the limit must not be cached")
	}
	c := app.NewContext(0)
	if got := GetClientIP(c, list); got != "0.0.0.0" {
		t.Errorf("beyond-limit list must still resolve correctly, got %q", got)
	}
}

// TestTrustedProxySetFor_ContentBucketLimit 回归 R10：内容哈希桶表必须有界。
// 此前每次哈希 miss 都无条件创建桶（即使条目数已达上限、条目根本不会入库），
// 「每请求传入新清单」的病态用法让桶表无界增长（每桶一个 mutex + sync.Map
// 条目，长期运行服务缓慢泄漏内存）。修复后桶表与条目表同样有上限：超限的
// 新清单逐请求现算（正确性不变，仅丢缓存收益），已缓存清单不被淘汰。
func TestTrustedProxySetFor_ContentBucketLimit(t *testing.T) {
	resetProxyCaches()

	// 先缓存一份稳定清单：桶表写满后它必须仍在（拒绝新桶 ≠ 淘汰旧桶）。
	stable := []string{"192.0.2.0/24"}
	stableSet := trustedProxySetFor(stable)
	if stableSet == nil {
		t.Fatal("stable list must resolve")
	}

	// 病态用法：每请求一份全新清单（内容各不相同）。2000 > 两类上限，
	// 足以覆盖「条目表已满 → 空桶仍被创建」的路径。
	const distinctLists = 2000
	for i := range distinctLists {
		_ = trustedProxySetFor([]string{fmt.Sprintf("10.%d.%d.%d/32", (i>>16)&0xff, (i>>8)&0xff, i&0xff)})
	}

	buckets := 0
	proxySetBuckets.Range(func(_, _ any) bool {
		buckets++
		return true
	})
	if buckets > proxyBucketTableLimit {
		t.Fatalf("content-hash bucket table grew to %d (want <= %d): empty buckets are created on miss even after the entry limit", buckets, proxyBucketTableLimit)
	}
	if got := proxySetBucketCount.Load(); int(got) != buckets {
		t.Fatalf("bucket counter = %d, map length = %d (counter must track the hard bound)", got, buckets)
	}
	if n := proxySetCacheSize.Load(); n > proxySetCacheLimit {
		t.Fatalf("content cache entries = %d, want <= %d", n, proxySetCacheLimit)
	}

	// 超限后传入的清单仍解析正确（走现算路径）。
	late := []string{"203.0.113.0/24"}
	if got := trustedProxySetFor(late); got == nil {
		t.Fatal("beyond-limit list must still resolve correctly")
	}

	// 已缓存的清单不被淘汰：同内容的新切片仍命中同一集合指针。
	if got := trustedProxySetFor([]string{"192.0.2.0/24"}); got != stableSet {
		t.Fatal("refusing new buckets must not evict already-cached lists")
	}
}

// TestTrustedProxySetFor_ContentBucketLimit_Concurrent 并发压测桶表上限：
// 多个 goroutine 同时灌入互不相同的清单，桶数/条目数都不越界、计数器与
// map 表长一致（上限是硬上界而非近似），每条清单结果仍正确（-race 验证）。
func TestTrustedProxySetFor_ContentBucketLimit_Concurrent(t *testing.T) {
	resetProxyCaches()

	const (
		workers   = 16
		perWorker = 200 // 16*200 = 3200 份不同清单，超过两类上限
	)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := range perWorker {
				n := w*perWorker + i
				list := []string{fmt.Sprintf("10.%d.%d.%d/32", (n>>16)&0xff, (n>>8)&0xff, n&0xff)}
				if set := trustedProxySetFor(list); set == nil {
					t.Errorf("list %v must resolve to a non-nil set", list)
					return
				}
			}
		}(w)
	}
	wg.Wait()

	buckets := 0
	proxySetBuckets.Range(func(_, _ any) bool {
		buckets++
		return true
	})
	if buckets > proxyBucketTableLimit {
		t.Fatalf("bucket table = %d, want <= %d", buckets, proxyBucketTableLimit)
	}
	if got := proxySetBucketCount.Load(); int(got) != buckets {
		t.Fatalf("bucket counter = %d, map length = %d (must stay in sync under concurrency)", got, buckets)
	}
	if n := proxySetCacheSize.Load(); n > proxySetCacheLimit {
		t.Fatalf("content cache entries = %d, want <= %d", n, proxySetCacheLimit)
	}
}

// --- Resolver：预构造形态（构造期严格解析 + error，热路径零清单处理） ---

func TestResolver_NewStrict(t *testing.T) {
	if _, err := New([]string{"10.0.0.0/8", "oops"}); err == nil {
		t.Error("New must reject invalid entries with an error (construction-time fail-fast)")
	}
	if _, err := New(nil); err != nil {
		t.Errorf("New(nil) must be legal (fail-closed), got %v", err)
	}
}

func TestResolver_Semantics(t *testing.T) {
	r, err := New([]string{"0.0.0.0/0"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	c := app.NewContext(0)
	c.Request.Header.Set("X-Forwarded-For", "9.9.9.9, 1.2.3.4")
	c.Request.Header.Set("X-Real-IP", "8.8.8.8")
	if got := r.GetClientIP(c); got != "9.9.9.9" {
		t.Errorf("Resolver.GetClientIP = %q, want 9.9.9.9 (leftmost original client)", got)
	}
	// New 构造（未声明 XRI 口径）：GetClientIPWithXRI 不得静默开启 XRI 采信。
	if got := r.GetClientIPWithXRI(c); got != "9.9.9.9" {
		t.Errorf("GetClientIPWithXRI on non-XRI resolver = %q, want 9.9.9.9", got)
	}

	rx, err := NewWithXRI([]string{"0.0.0.0/0"})
	if err != nil {
		t.Fatalf("NewWithXRI: %v", err)
	}
	if got := rx.GetClientIP(c); got != "9.9.9.9" {
		t.Errorf("GetClientIP must ignore X-Real-IP even on XRI resolver, got %q", got)
	}
	if got := rx.GetClientIPWithXRI(c); got != "9.9.9.9" {
		t.Errorf("GetClientIPWithXRI = %q, want 9.9.9.9 (XFF wins over X-Real-IP)", got)
	}

	// XFF 缺失时 XRI 变体才用 X-Real-IP。
	c2 := app.NewContext(0)
	c2.Request.Header.Set("X-Real-IP", "8.8.8.8")
	if got := rx.GetClientIPWithXRI(c2); got != "8.8.8.8" {
		t.Errorf("GetClientIPWithXRI(no XFF) = %q, want 8.8.8.8", got)
	}
	if got := r.GetClientIP(c2); got != "0.0.0.0" {
		t.Errorf("GetClientIP(no XFF) = %q, want 0.0.0.0 (X-Real-IP untrusted)", got)
	}
}

func TestResolver_NilSafe(t *testing.T) {
	c := app.NewContext(0)
	c.Request.Header.Set("X-Forwarded-For", "1.2.3.4")
	// nil set / nil resolver：fail-closed（不信任任何代理头，与 GetClientIPWithSet(nil) 一致）。
	if got := NewFromSet(nil).GetClientIP(c); got != "0.0.0.0" {
		t.Errorf("NewFromSet(nil).GetClientIP = %q, want 0.0.0.0", got)
	}
	var nilResolver *Resolver
	if got := nilResolver.GetClientIP(c); got != "0.0.0.0" {
		t.Errorf("nil resolver GetClientIP = %q, want 0.0.0.0 (fail-closed)", got)
	}
	if got := nilResolver.GetClientIP(nil); got != "" {
		t.Errorf("nil resolver + nil ctx = %q, want empty", got)
	}
	// NewFromSet 复用已有集合：与包级 WithSet 变体逐字一致。
	set, err := convert.NewTrustedProxySet([]string{"0.0.0.0/0"})
	if err != nil {
		t.Fatalf("NewTrustedProxySet: %v", err)
	}
	if got := NewFromSet(set).GetClientIP(c); got != GetClientIPWithSet(c, set) {
		t.Errorf("NewFromSet semantics diverge from GetClientIPWithSet: %q vs %q",
			NewFromSet(set).GetClientIP(c), GetClientIPWithSet(c, set))
	}
}

// --- 基准（#174 验收判据：量化清单形态 vs 预构造形态） ---

// benchList 是 100 条 CIDR 的可信代理清单（多级网关 + 云 LB 段的典型规模）。
var benchList = func() []string {
	out := make([]string, 0, 100)
	for i := range 100 {
		out = append(out, fmt.Sprintf("10.%d.%d.0/24", i/256, i%256))
	}
	return out
}()

// BenchmarkGetClientIP_ListVariant_CacheHit 缓存命中路径：每请求只剩指纹计算
// + 网段包含判定。
func BenchmarkGetClientIP_ListVariant_CacheHit(b *testing.B) {
	c := app.NewContext(0)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = GetClientIP(c, benchList)
	}
}

// BenchmarkGetClientIPWithSet_PreParsed 预构造基线：WithSet / Resolver 形态。
func BenchmarkGetClientIPWithSet_PreParsed(b *testing.B) {
	set, err := convert.NewTrustedProxySet(benchList)
	if err != nil {
		b.Fatalf("NewTrustedProxySet: %v", err)
	}
	c := app.NewContext(0)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = GetClientIPWithSet(c, set)
	}
}

// BenchmarkGetClientIP_ParseEveryRequest 模拟修复前形态：每请求把整份清单
// ParseCIDR 一遍（pkg/convert.ResolveClientIP 的清单路径）。
func BenchmarkGetClientIP_ParseEveryRequest(b *testing.B) {
	c := app.NewContext(0)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = convert.ResolveClientIP(remoteAddr(c), c.Request.Header.Get("X-Forwarded-For"), benchList)
	}
}

// --- #297 回归：unix 域套接字对端归一为回环 ---

// remoteAddrConn 是只定制 RemoteAddr 的 network.Conn 测试桩（unix 对端构造用）。
type remoteAddrConn struct {
	*mock.Conn
	remote net.Addr
}

func (c *remoteAddrConn) RemoteAddr() net.Addr { return c.remote }

// newUnixPeerContext 构造对端为 unix 域套接字的请求上下文。
func newUnixPeerContext(network string) *app.RequestContext {
	c := app.NewContext(0)
	c.SetConn(&remoteAddrConn{
		Conn:   &mock.Conn{},
		remote: &net.UnixAddr{Name: "@", Net: network},
	})
	return c
}

// TestGetClientIP_UnixSocketPeer 回归 #297：unix 对端的 RemoteAddr().String()
// 是 socket 路径（"@"），此前被原样当成客户端 IP 返回。与 hertz 缺省语义
// 对齐后必须归一为 127.0.0.1（并作为回环参与可信代理判定）。
func TestGetClientIP_UnixSocketPeer(t *testing.T) {
	for _, network := range []string{"unix", "unixgram", "unixpacket"} {
		t.Run(network, func(t *testing.T) {
			// 验收判据：默认可信代理 + 无代理头 ⇒ 127.0.0.1（此前为 "@"）。
			c := newUnixPeerContext(network)
			if got := GetClientIPWithDefaultProxies(c); got != "127.0.0.1" {
				t.Errorf("default proxies, no XFF: clientip = %q, want 127.0.0.1", got)
			}

			// 归一为回环后默认可信网段（含 127.0.0.0/8）采信 XFF——
			// 与 hertz 缺省「unix 对端按回环信任」一致。
			c.Request.Header.Set("X-Forwarded-For", "9.9.9.9, 1.2.3.4")
			if got := GetClientIPWithDefaultProxies(c); got != "1.2.3.4" {
				t.Errorf("default proxies, XFF: clientip = %q, want 1.2.3.4 (unix peer trusted as loopback)", got)
			}

			// 显式清单不含回环：对端不可信 ⇒ XFF 不采信，仍返回归一的回环。
			if got := GetClientIP(c, []string{"10.0.0.0/8"}); got != "127.0.0.1" {
				t.Errorf("untrusted list: clientip = %q, want 127.0.0.1 (never the socket path)", got)
			}

			// Resolver 形态同样吃到归一（内部共用 remoteAddr）。
			r, err := New([]string{"127.0.0.0/8"})
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			if got := r.GetClientIP(c); got != "1.2.3.4" {
				t.Errorf("Resolver: clientip = %q, want 1.2.3.4", got)
			}
		})
	}
}
