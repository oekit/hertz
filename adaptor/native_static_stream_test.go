package adaptor

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/cloudwego/hertz/pkg/common/ut"
)

// trackingFS 记录 Open/Read/Close 次数，用来证明静态 handler 走的是流式路径：
// GET 返回时文件内容还没被读入内存，HEAD 则一次 Read 都不发生。
type trackingFS struct {
	fsys      fs.FS
	opens     int
	reads     int
	readBytes int64
	closes    int
}

func (t *trackingFS) Open(name string) (fs.File, error) {
	t.opens++
	f, err := t.fsys.Open(name)
	if err != nil {
		return nil, err
	}
	return &trackingFile{fs: t, File: f}, nil
}

type trackingFile struct {
	fs *trackingFS
	fs.File
}

func (f *trackingFile) Read(p []byte) (int, error) {
	n, err := f.File.Read(p)
	f.fs.reads++
	f.fs.readBytes += int64(n)
	return n, err
}

func (f *trackingFile) Close() error {
	f.fs.closes++
	return f.File.Close()
}

// TestNativeStatic_GetStreamsWithoutReadingBody GET 经 SetBodyStream 挂流：
// handler 返回时文件一次都没被 Read，真正写出响应体时才流式读取，并在结束
// 后关闭句柄（不再 fs.ReadFile 整文件进内存）。
func TestNativeStatic_GetStreamsWithoutReadingBody(t *testing.T) {
	const body = "streamed-content"
	fsys := &trackingFS{fsys: fstest.MapFS{"a.txt": {Data: []byte(body)}}}
	e := newTestEngine()
	e.GET("/static/*filepath", NativeStaticFSHandler("/static", fsys))

	ctx := ut.CreateUtRequestContext("GET", "/static/a.txt", &ut.Body{})
	ctx.SetConn(&MockConn{})
	e.ServeHTTP(context.Background(), ctx)

	if ctx.Response.StatusCode() != 200 {
		t.Fatalf("code=%d", ctx.Response.StatusCode())
	}
	if reads := fsys.reads; reads != 0 {
		t.Errorf("handler must not read file body before serialization, reads=%d", reads)
	}
	if !ctx.Response.IsBodyStream() {
		t.Fatal("response body must be a stream")
	}
	if got := ctx.Response.Header.ContentLength(); got != len(body) {
		t.Errorf("Content-Length=%d, want %d", got, len(body))
	}

	got, err := ctx.Response.BodyE()
	if err != nil {
		t.Fatalf("BodyE: %v", err)
	}
	if string(got) != body {
		t.Errorf("body=%q, want %q", got, body)
	}
	if fsys.reads == 0 {
		t.Error("stream must be read while writing body")
	}
	if fsys.closes != 1 {
		t.Errorf("file must be closed after stream drained once, closes=%d", fsys.closes)
	}
}

// TestNativeStatic_HeadDoesNotReadFile HEAD 只回头不回体：长度来自 Stat，
// 文件内容一次都不读，句柄仍会被关闭。
func TestNativeStatic_HeadDoesNotReadFile(t *testing.T) {
	const body = "0123456789"
	fsys := &trackingFS{fsys: fstest.MapFS{"a.txt": {Data: []byte(body)}}}
	e := newTestEngine()
	e.HEAD("/static/*filepath", NativeStaticFSHandler("/static", fsys))

	ctx := ut.CreateUtRequestContext("HEAD", "/static/a.txt", &ut.Body{})
	ctx.SetConn(&MockConn{})
	e.ServeHTTP(context.Background(), ctx)

	if ctx.Response.StatusCode() != 200 {
		t.Fatalf("code=%d", ctx.Response.StatusCode())
	}
	if fsys.reads != 0 {
		t.Errorf("HEAD must not read file body, reads=%d readBytes=%d", fsys.reads, fsys.readBytes)
	}
	if ctx.Response.IsBodyStream() {
		t.Error("HEAD must not attach body stream")
	}
	if fsys.closes != 1 {
		t.Errorf("HEAD must close file handle, closes=%d", fsys.closes)
	}
	if got := ctx.Response.Header.ContentLength(); got != len(body) {
		t.Errorf("Content-Length=%d, want %d", got, len(body))
	}
}

// TestNativeStatic_DirectoryIsMiss 目录按 miss 处理：静态变体 404，SPA 变体
// 回退入口文件（旧实现由 fs.ReadFile 报错兜住，Open 改造后靠 IsDir 显式判定）。
func TestNativeStatic_DirectoryIsMiss(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>index</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	fsys := os.DirFS(dir)

	t.Run("StaticFSHandler 404", func(t *testing.T) {
		e := newTestEngine()
		e.GET("/*filepath", NativeStaticFSHandler("", fsys))
		code, _ := PerformRequest(e, "GET", "/assets", nil)
		if code != 404 {
			t.Fatalf("directory should be 404, got %d", code)
		}
	})

	t.Run("SPAHandler 回退 index", func(t *testing.T) {
		e := newTestEngine()
		e.GET("/*filepath", NativeStaticSPAHandler("", fsys))
		code, out := PerformRequest(e, "GET", "/assets", nil)
		if code != 200 {
			t.Fatalf("SPA directory path should fall back to index, got %d", code)
		}
		if !bytes.Contains(out, []byte("<html>index</html>")) {
			t.Fatalf("SPA body missing index content: %q", out)
		}
	})
}
