package adaptor

import (
	"context"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
)

// NativeStaticFSHandler 返回真正「零 adaptor 转换」的 Hertz 原生静态 handler。
//
// 与 StaticFSHandler 的区别：后者内部仍是 adaptor.HertzHandler(http.FileServer)，
// 每次请求都要过 net/http Request⇄RequestContext 适配；本 handler 直接
// fsys.Open + Stat + Response.SetBodyStream，热路径上无转换、也不把整份文件
// 读进内存再拷进响应缓冲（上游 pkg/app/fs.go 同款流式路径）。
//
// 语义对齐 net/http.FileServer 的常见子集：
//   - Content-Type 走 mime.TypeByExtension（与 net/http 同表）
//   - 支持 HEAD（只回头不回体：长度取自 Stat，不读文件内容）
//   - 文件不存在/路径非法 → 404 + X-Content-Type-Options: nosniff
//   - 路径穿越：拒绝含 ".." / 非法字符的路径（fs.ValidPath）
//
// 缓存策略**不写死**：默认不发 Cache-Control，由调用方用 WithNativeCacheControl
// 注入，或在 Handler 外自行加头。
//
// 示例：
//
//	//go:embed static/*
//	var assets embed.FS
//	sub, _ := fs.Sub(assets, "static")
//	h.GET("/static/*filepath", adaptor.NativeStaticFSHandler("/static", sub,
//	    adaptor.WithNativeCacheControl("no-cache")))
//
// prefix 与路由参数 filepath 拼接后在 fsys 内查找（"/static" + "/css/a.css"
// → 查 "css/a.css"）。若 fsys 根下仍带同名目录，可继续传带目录的 FS。
//
// 前端单页应用（history 路由）用 NativeStaticSPAHandler：它在本 handler 的基础上
// 加「miss → 回退 index.html」与 immutable/no-cache 双档缓存。
func NativeStaticFSHandler(prefix string, fsys fs.FS, opts ...NativeStaticOption) app.HandlerFunc {
	cfg := newNativeStaticConfig(prefix, opts...)
	return func(ctx context.Context, c *app.RequestContext) {
		name, ok := resolveNativeStaticPath(c, cfg)
		if !ok || name == "" {
			notFound(c)
			return
		}
		f, info, err := openNativeFile(fsys, name)
		if err != nil {
			notFound(c)
			return
		}
		serveNativeFile(c, name, f, info.Size(), cfg.cacheControl, cfg.extraHeaders)
	}
}

// openNativeFile 打开可服务的常规文件（目录与打开/Stat 失败一律按 miss）。
//
// 目录在旧实现里由 fs.ReadFile 报错充当 miss；改为 Open 后必须显式判定
// IsDir，否则 os.DirFS 的目录会被当命中、把目录句柄挂成响应流。错误路径
// 关闭句柄的失败并入返回错误（不静默吞掉，硬规则禁 _ 忽略 error）。
func openNativeFile(fsys fs.FS, name string) (fs.File, fs.FileInfo, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		if cerr := f.Close(); cerr != nil {
			return nil, nil, errors.Join(err, cerr)
		}
		return nil, nil, err
	}
	if info.IsDir() {
		if cerr := f.Close(); cerr != nil {
			return nil, nil, cerr
		}
		return nil, nil, fs.ErrNotExist
	}
	return f, info, nil
}

// newNativeStaticConfig 归一化配置：选项按调用顺序套用，nil 选项跳过。
func newNativeStaticConfig(prefix string, opts ...NativeStaticOption) nativeStaticConfig {
	cfg := nativeStaticConfig{prefix: strings.Trim(prefix, "/")}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return cfg
}

// resolveNativeStaticPath 把请求路径折算成 fsys 内的相对路径。
//
// prefix 必须落在**路径段边界**上：剥挂载前缀后余串必须以 "/" 开头或为空，
// 否则按 miss 处理（#170）。TrimPrefix 不校验边界会把 "/staticfoo/a.js" 的
// "/static" 剥成 "foo/a.js"——该路径与 "/static/a.js" 解析到同一 fsys 文件，
// 产生未声明的别名路径（缓存键/审计路径口径分裂）。精确路由
// "/static/*filepath" 下不可达，但 prefix 非空 + catch-all 兜底路由（SPA
// 根挂载形态）组合完全可能。
//
// ok=false 表示路径非法（穿越/空段/非规范形态/前缀未落在段边界）；name
// 可能为空串，含义是**fsys 根**——普通静态 handler 视为 miss（根不是文件），
// SPA handler 视为「交给 index」。两者对空串的态度不同，故由调用方判。
func resolveNativeStaticPath(c *app.RequestContext, cfg nativeStaticConfig) (string, bool) {
	p := string(c.Path())
	rest := p
	if cfg.prefix != "" {
		mount := "/" + cfg.prefix
		if !strings.HasPrefix(p, mount) {
			return "", false
		}
		rest = p[len(mount):]
		if rest != "" && !strings.HasPrefix(rest, "/") {
			// 前缀没落在段边界（/staticfoo 相对 /static）：按 miss，
			// 不把半段折算进 fsys（别名路径分裂缓存键与审计口径）
			return "", false
		}
	}
	name := strings.TrimPrefix(rest, "/")
	if name == "" {
		return "", true
	}
	// 与 net/http.FileServer 一致：清理后拒绝穿越
	name = path.Clean("/" + name)
	name = strings.TrimPrefix(name, "/")
	if name == "" || name == "." || !fs.ValidPath(name) {
		return "", false
	}
	return name, true
}

// serveNativeFile 写响应：Content-Type 由扩展名推导，缓存与自定义头由调用方给。
//
// 静态托管最容易漏的是 HEAD——只回头不回体，否则 HEAD 请求会带一整份文件。
// 这里 HEAD 只取 Stat 的长度后立即关闭句柄，不读内容；GET/其他方法挂
// Response.SetBodyStream，由 hertz 序列化时 CopyZeroAlloc 直写连接（结束后
// 由 hertz 调用 stream 的 Close 关闭文件句柄），不再经过整文件内存拷贝。
func serveNativeFile(c *app.RequestContext, name string, f fs.File, size int64, cacheControl string, extraHeaders map[string]string) {
	if string(c.Method()) == http.MethodHead {
		// 先关句柄再定响应：关闭失败时交底 500，不把半残状态当成功。
		if err := f.Close(); err != nil {
			c.SetStatusCode(http.StatusInternalServerError)
			return
		}
		setNativeHeaders(c, name, cacheControl, extraHeaders)
		c.Response.SkipBody = true
		// HEAD/GET 同口径携带 Content-Length（#593）：HEAD 不挂流，长度取自
		// Stat（RFC 9110 §9.3.2：HEAD SHOULD 携带与 GET 相同的表示头字段）。
		c.Response.Header.SetContentLength(int(size))
		c.SetStatusCode(http.StatusOK)
		return
	}
	setNativeHeaders(c, name, cacheControl, extraHeaders)
	c.SetStatusCode(http.StatusOK)
	// SetBodyStream 内部 ResetBody 并设置 Content-Length=size
	c.Response.SetBodyStream(f, int(size))
}

// setNativeHeaders 写 Content-Type / 缓存 / 自定义头（GET 与 HEAD 同口径）。
func setNativeHeaders(c *app.RequestContext, name, cacheControl string, extraHeaders map[string]string) {
	ctype := mime.TypeByExtension(path.Ext(name))
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	c.SetContentType(ctype)
	if cacheControl != "" {
		c.Header("Cache-Control", cacheControl)
	}
	for k, v := range extraHeaders {
		c.Header(k, v)
	}
}

type nativeStaticConfig struct {
	prefix       string
	cacheControl string
	extraHeaders map[string]string

	// SPA 形态专用（NativeStaticFSHandler 不读这些字段）。
	spaIndex          string
	spaImmutable      []string
	spaImmutableCache string
	spaSkip           []string
	spaServeDotted    bool
}

// NativeStaticOption 配置 NativeStaticFSHandler / NativeStaticSPAHandler。
type NativeStaticOption func(*nativeStaticConfig)

// WithNativeCacheControl 设置 Cache-Control 响应头。默认不发送——缓存策略归调用方。
//
// SPA 变体里它是**非 immutable 文件**（含 index.html）那一档的值；未设置时
// SPA 变体缺省 no-cache。
func WithNativeCacheControl(v string) NativeStaticOption {
	return func(c *nativeStaticConfig) { c.cacheControl = v }
}

// WithNativeHeader 追加自定义响应头（同名覆盖）。
func WithNativeHeader(k, v string) NativeStaticOption {
	return func(c *nativeStaticConfig) {
		if c.extraHeaders == nil {
			c.extraHeaders = map[string]string{}
		}
		c.extraHeaders[k] = v
	}
}

func notFound(c *app.RequestContext) {
	c.Header("X-Content-Type-Options", "nosniff")
	c.SetStatusCode(http.StatusNotFound)
	c.Header("Content-Type", "text/plain; charset=utf-8")
	_, _ = c.WriteString("404 page not found\n")
}
