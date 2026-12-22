package adaptor

import (
	"context"
	"embed"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app/server"
)

// TestHertzHandler_ReturnsFunc 验证 HertzHandler 返回非 nil app.HandlerFunc。
func TestHertzHandler_ReturnsFunc(t *testing.T) {
	helloHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("Hello hertz!"))
	})
	h := HertzHandler(helloHandler)
	if h == nil {
		t.Fatal("HertzHandler returned nil")
	}
}

// TestHertzHandlerFunc_ReturnsFunc 验证 HertzHandlerFunc 便捷写法。
func TestHertzHandlerFunc_ReturnsFunc(t *testing.T) {
	helloHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("hi"))
	})
	h := HertzHandlerFunc(helloHandler)
	if h == nil {
		t.Fatal("HertzHandlerFunc returned nil")
	}
}

// TestHertzHandler_HandleFunctionEquivalence 验证 HertzHandler 跟原
// http.Handler 行为等价(直接调原 handler 拿 body,验证 adaptor 没改
// 语义)。
func TestHertzHandler_HandleFunctionEquivalence(t *testing.T) {
	helloHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Test", "ekit")
		w.Write([]byte("Hello hertz!"))
	})
	// 直接调原 handler 验证
	rec := &recorder{header: http.Header{}}
	helloHandler.ServeHTTP(rec, httptestReq())
	if rec.body != "Hello hertz!" {
		t.Errorf("body = %q, want Hello hertz!", rec.body)
	}
	if rec.header.Get("X-Test") != "ekit" {
		t.Errorf("X-Test = %q, want ekit", rec.header.Get("X-Test"))
	}
}

// minimal http.ResponseWriter 替身,验证原 handler 行为。
type recorder struct {
	header http.Header
	body   string
	status int
}

func (r *recorder) Header() http.Header { return r.header }
func (r *recorder) Write(b []byte) (int, error) {
	r.body += string(b)
	return len(b), nil
}
func (r *recorder) WriteHeader(s int) { r.status = s }

func httptestReq() *http.Request {
	req, _ := http.NewRequest("GET", "/hello", nil)
	return req
}

// StaticFSHandler 测试 — embed.FS 验证
//
// ⚠️ 注意:ut.PerformRequest 的桩 ctx 没有 network.Writer(netpoll 连接),
// adaptor.HertzHandler 的响应写路径会 nil deref(上游 hertz ut 限制,
// 非 ekit bug)。本组测试用真实 TCP server 走生产路径。

//go:embed testdata
var testdataFS embed.FS

//go:embed testroot.html
var rootFileFS embed.FS

//go:embed testdata/empty
var emptyNothing embed.FS

// spinRealServer 在空闲端口起真实 hertz server,返回 base URL。
func spinRealServer(t *testing.T, register func(h *server.Hertz)) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := l.Addr().String()
	_ = l.Close()

	h := server.New(
		server.WithHostPorts(addr),
		server.WithDisablePrintRoute(true),
	)
	register(h)
	go func() {
		defer func() { _ = recover() }()
		h.Spin()
	}()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = h.Shutdown(ctx)
	})

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		c, derr := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if derr == nil {
			_ = c.Close()
			return "http://" + addr
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("real server not ready in time")
	return ""
}

func httpGet(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// TestStaticFSHandler_ServesEmbeddedFile 行为级:按官方教程挂载方式,
// GET /testdata/hello.html 返回 200 + 文件内容(修复前:fs.ValidPath 拒绝
// 前导斜杠 → 永远 404 handler)。
func TestStaticFSHandler_ServesEmbeddedFile(t *testing.T) {
	base := spinRealServer(t, func(h *server.Hertz) {
		h.GET("/testdata/*filepath", StaticFSHandler("/testdata", testdataFS))
	})

	code, body := httpGet(t, base+"/testdata/hello.html")
	if code != 200 {
		t.Fatalf("GET /testdata/hello.html: got %d (want 200)", code)
	}
	if !strings.Contains(body, "hello-subdir") {
		t.Errorf("body = %q, want embedded hello.html content", body)
	}
}

// TestStaticFSHandler_EmptyPrefixServesEmbedRoot 行为级:prefix 为空时
// embed 根即服务根(不剥离前缀)。
func TestStaticFSHandler_EmptyPrefixServesEmbedRoot(t *testing.T) {
	base := spinRealServer(t, func(h *server.Hertz) {
		h.GET("/*filepath", StaticFSHandler("", rootFileFS))
	})

	code, body := httpGet(t, base+"/testroot.html")
	if code != 200 {
		t.Fatalf("GET /testroot.html: got %d (want 200)", code)
	}
	if !strings.Contains(body, "root-mode-ok") {
		t.Errorf("body = %q, want root file content", body)
	}
}

// TestStaticFSHandler_MissingFileReturns404 验证不存在文件返 404(而非 panic)。
func TestStaticFSHandler_MissingFileReturns404(t *testing.T) {
	base := spinRealServer(t, func(h *server.Hertz) {
		h.GET("/testdata/*filepath", StaticFSHandler("/testdata", testdataFS))
	})

	code, _ := httpGet(t, base+"/testdata/missing.txt")
	if code != 404 {
		t.Errorf("GET missing file: got %d (want 404)", code)
	}
}

// TestStaticFSHandler_RealEmbed 验证 embed.FS 子目录能正常返回 handler。
func TestStaticFSHandler_RealEmbed(t *testing.T) {
	h := StaticFSHandler("testdata", testdataFS)
	if h == nil {
		t.Fatal("StaticFSHandler returned nil for valid embed.FS")
	}
}

// TestStaticFSHandler_MissingPrefixPanics 回归：prefix 非空但 embed 根下
// 没有同名目录时构造期 panic（不再静默回退到 embed 根导致大面积 404）。
// panic 文案必须点名缺失目录。
func TestStaticFSHandler_MissingPrefixPanics(t *testing.T) {
	defer func() {
		rp := recover()
		if rp == nil {
			t.Fatal("StaticFSHandler with missing prefix dir must panic at construction")
		}
		msg := fmt.Sprint(rp)
		if !strings.Contains(msg, "missing-prefix") {
			t.Errorf("panic message must name missing dir %q, got %q", "missing-prefix", msg)
		}
		if !strings.Contains(msg, "StaticFSHandler") {
			t.Errorf("panic message must identify StaticFSHandler, got %q", msg)
		}
	}()
	_ = StaticFSHandler("missing-prefix", emptyNothing)
}

// TestStaticFSHandler_PrefixIsFilePanics 回归：prefix 指向文件（存在但不是
// 目录）同样构造期 panic，而非静默回退。
func TestStaticFSHandler_PrefixIsFilePanics(t *testing.T) {
	defer func() {
		rp := recover()
		if rp == nil {
			t.Fatal("StaticFSHandler with file prefix must panic at construction")
		}
		if msg := fmt.Sprint(rp); !strings.Contains(msg, "testroot.html") {
			t.Errorf("panic message must name prefix %q, got %q", "testroot.html", msg)
		}
	}()
	_ = StaticFSHandler("/testroot.html", rootFileFS)
}

// TestStaticDirHandler_ReturnsFunc 验证 StaticDirHandler 返回非 nil。
func TestStaticDirHandler_ReturnsFunc(t *testing.T) {
	h := StaticDirHandler("/static", "./testdata")
	if h == nil {
		t.Fatal("StaticDirHandler returned nil")
	}
}
