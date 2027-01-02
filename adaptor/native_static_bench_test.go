package adaptor

import (
	"bytes"
	"context"
	"io"
	"testing"
	"testing/fstest"

	"github.com/cloudwego/hertz/pkg/common/ut"
)

// benchNativeStatic 用 1 MiB 文件量服务端出让响应路径：ServeHTTP 之后经
// BodyWriteTo(io.Discard) 模拟真实连接写出（GET 走 body stream 零拷贝，
// HEAD 只回头）。对照旧实现 fs.ReadFile 的整文件缓冲分配。
func benchNativeStatic(b *testing.B, method string) {
	data := bytes.Repeat([]byte("x"), 1<<20)
	fsys := fstest.MapFS{"big.txt": {Data: data}}
	e := newTestEngine()
	h := NativeStaticFSHandler("/static", fsys)
	e.GET("/static/*filepath", h)
	e.HEAD("/static/*filepath", h)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ctx := ut.CreateUtRequestContext(method, "/static/big.txt", &ut.Body{})
		ctx.SetConn(&MockConn{})
		e.ServeHTTP(context.Background(), ctx)
		if err := ctx.Response.BodyWriteTo(io.Discard); err != nil {
			b.Fatal(err)
		}
		ctx.Response.Reset()
	}
}

// BenchmarkNativeStatic_Get1MiB GET 服务 1 MiB 文件（流式写出）。
func BenchmarkNativeStatic_Get1MiB(b *testing.B) { benchNativeStatic(b, "GET") }

// BenchmarkNativeStatic_Head1MiB HEAD 服务 1 MiB 文件（只回头，不读内容）。
func BenchmarkNativeStatic_Head1MiB(b *testing.B) { benchNativeStatic(b, "HEAD") }
