package adaptor

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/cloudwego/hertz/pkg/common/ut"
)

// responseContentLength 从 PerformRequest 渲染出的响应报文里取 Content-Length 头值；
// 缺失返回空串。
func responseContentLength(out []byte) string {
	for _, line := range strings.Split(string(out), "\r\n") {
		if len(line) >= len("content-length:") && strings.EqualFold(line[:len("content-length:")], "content-length:") {
			return strings.TrimSpace(line[len("content-length:"):])
		}
	}
	return ""
}

// TestNativeStatic_HeadContentLength 回归（#593）：HEAD 命中已有静态文件时
// 必须携带与同路径 GET 一致的 Content-Length（RFC 9110 §9.3.2：HEAD 响应
// SHOULD 携带与 GET 相同的表示头字段）。旧实现 serveNativeFile 在 HEAD 早退
// 分支直接 return、从不写 Content-Length（GET 由 c.Write 才补头）⇒ HEAD
// 「长度不可知」，与同路径 GET 自相矛盾。SPA 回退（index.html）同口径。
func TestNativeStatic_HeadContentLength(t *testing.T) {
	const fileBody = "hello world" // 11 字节
	const indexBody = "<html>spa-index</html>"
	fsys := fstest.MapFS{
		"a.txt":      {Data: []byte(fileBody)},
		"index.html": {Data: []byte(indexBody)},
	}

	t.Run("NativeStaticFSHandler", func(t *testing.T) {
		h := NativeStaticFSHandler("/static", fsys)
		e := newTestEngine()
		e.GET("/static/*filepath", h)
		e.HEAD("/static/*filepath", h)

		_, getOut := PerformRequest(e, "GET", "/static/a.txt", &ut.Body{})
		_, headOut := PerformRequest(e, "HEAD", "/static/a.txt", &ut.Body{})

		want := "11"
		if got := responseContentLength(getOut); got != want {
			t.Fatalf("GET Content-Length = %q, want %q（out=%q）", got, want, getOut)
		}
		if got := responseContentLength(headOut); got != want {
			t.Fatalf("HEAD Content-Length = %q, want %q（与同路径 GET 一致；out=%q）", got, want, headOut)
		}
		// HEAD 不带响应体（只回头不回体）
		if i := strings.Index(string(headOut), "\r\n\r\n"); i >= 0 && len(string(headOut)) > i+4 {
			t.Fatalf("HEAD 不应携带响应体，实际报文: %q", headOut)
		}
	})

	t.Run("NativeStaticSPAHandler 命中已有文件", func(t *testing.T) {
		h := NativeStaticSPAHandler("", fsys)
		e := newTestEngine()
		e.GET("/*filepath", h)
		e.HEAD("/*filepath", h)

		_, getOut := PerformRequest(e, "GET", "/a.txt", &ut.Body{})
		_, headOut := PerformRequest(e, "HEAD", "/a.txt", &ut.Body{})
		if got := responseContentLength(getOut); got != "11" {
			t.Fatalf("GET Content-Length = %q, want 11（out=%q）", got, getOut)
		}
		if got := responseContentLength(headOut); got != "11" {
			t.Fatalf("HEAD Content-Length = %q, want 11（out=%q）", got, headOut)
		}
	})

	t.Run("NativeStaticSPAHandler 回退 index.html", func(t *testing.T) {
		h := NativeStaticSPAHandler("", fsys)
		e := newTestEngine()
		e.GET("/*filepath", h)
		e.HEAD("/*filepath", h)

		_, getOut := PerformRequest(e, "GET", "/users/42/settings", &ut.Body{})
		_, headOut := PerformRequest(e, "HEAD", "/users/42/settings", &ut.Body{})
		want := itoa(len(indexBody))
		if got := responseContentLength(getOut); got != want {
			t.Fatalf("GET 回退 index Content-Length = %q, want %q（out=%q）", got, want, getOut)
		}
		if got := responseContentLength(headOut); got != want {
			t.Fatalf("HEAD 回退 index Content-Length = %q, want %q（out=%q）", got, want, headOut)
		}
	})
}
