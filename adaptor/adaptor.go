// Package adaptor 提供 hertz-contrib/adaptor 常用 helper,让 ekit 业务
// 用 1 行代码把 net/http 生态(http.FileServer / embed.FS /
// gorilla/websocket)接入 hertz。
//
// 官方依据:https://www.cloudwego.io/zh/docs/hertz/tutorials/basic-feature/http-adaptor/
// (2025-05-21 新教程)。背景:
//   - 淘汰长期没有良好维护的 hertz app.FS
//   - 通过官方 net/http 生态提供兼容性更好、性能也不差的 fs
//   - 允许在 hertz 用 http.FileServer / embed.FS / gorilla/websocket
//
// 设计:ekit 包装 4 个最常见场景,1 行挂载。
// 生命周期: Experimental
package adaptor

import (
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/adaptor"
)

// HertzHandler 透传 hertz-contrib adaptor.HertzHandler(http.Handler),
// 让业务不用记 import 长路径。直接传 hertz 注册用。
//
// 官方依据:https://www.cloudwego.io/zh/docs/hertz/tutorials/basic-feature/http-adaptor/
// "adaptor.HertzHandler 允许你将现有的 http.HandlerFunc 方法直接转为 HertzHandler"
func HertzHandler(h http.Handler) app.HandlerFunc {
	return adaptor.HertzHandler(h)
}

// HertzHandlerFunc 是 HertzHandler 的便捷写法,接 http.HandlerFunc 而不是
// http.Handler。
func HertzHandlerFunc(h http.HandlerFunc) app.HandlerFunc {
	return adaptor.HertzHandler(h)
}

// StaticFSHandler 用 embed.FS 提供静态资源服务(prefix = URL 前缀,
// "/static/*filepath")。封装 net/http.FileServer(http.FS(efs)) +
// adaptor.HertzHandler + http.StripPrefix,业务 1 行挂载:
//
//	//go:embed static/*
//	var staticFS embed.FS
//	h.GET("/static/*filepath", hertzadaptor.StaticFSHandler("/static", staticFS))
//
// 前缀解析规则(2026-09-05 复审修复:原实现 fs.Sub(efs, "/static") 被
// fs.ValidPath 拒绝前导斜杠 → 永远 404;且无 StripPrefix,子 FS 双重前缀):
//   - prefix 非空(trim 斜杠后,如 "static")：embed 根下必须存在同名目录，
//     以该目录为根并剥离 URL 前缀（FileServer 只看到前缀后的子路径）；
//     目录缺失/不是目录时**构造期 panic**（fail-fast，对齐
//     NativeStaticSPAHandler 入口校验风格，panic 文案点名缺失目录并列出
//     embed 根条目）；
//   - prefix 为空：以 embed 根为根直接托管（不再剥离前缀）。
//
// 2026-12 深挖修复：此前 prefix 非空但 embed 根下无同名目录时静默回退到
// 「embed 根为服务根 + StripPrefix」，请求被映射到错误层级、表现为大面积
// 404 却无任何启动期信号。现在与 NativeStaticSPAHandler 一样构造期暴露。
//
// 官方依据:https://www.cloudwego.io/zh/docs/hertz/tutorials/basic-feature/http-adaptor/
// 例子:
//
//	staticFS := adaptor.HertzHandler(http.FileServer(http.FS(staticFiles)))
//	h.GET("/static/*filepath", staticFS)
//
// 注意：内部仍是 adaptor.HertzHandler(http.FileServer)，每次请求过
// net/http ⇄ RequestContext 转换。静态资源热路径想要零转换请用
// NativeStaticFSHandler。
func StaticFSHandler(prefix string, efs embed.FS) app.HandlerFunc {
	root := strings.Trim(prefix, "/")
	if root == "" {
		// prefix 为空：embed 根即服务根
		return adaptor.HertzHandler(http.FileServer(http.FS(efs)))
	}
	// fs.Sub 不检查目录是否存在(只查 ValidPath,缺失时静默包一个空
	// subFS → 全部 404),必须显式 Stat 确认同名目录真实存在。
	// 缺失的失效形态是「每个请求都 404、日志一个字都没有」——构造期
	// fail-fast，panic 列出 embed 根条目直接指出该改哪一层（对齐
	// NativeStaticSPAHandler 的 ensureSPAIndex）。
	if st, serr := fs.Stat(efs, root); serr != nil || !st.IsDir() {
		panic(fmt.Sprintf("adaptor: StaticFSHandler 在 embed.FS 根下找不到前缀目录 %q%s"+
			"——prefix 非空时 embed 内必须有同名目录（如 //go:embed static/* 对应 prefix \"/static\"）；"+
			"若要直接托管 embed 根请传 prefix=\"\"",
			root, spaRootHint(efs)))
	}
	sub, err := fs.Sub(efs, root)
	if err != nil {
		panic(fmt.Sprintf("adaptor: StaticFSHandler 无法以 embed 目录 %q 为服务根: %v", root, err))
	}
	return adaptor.HertzHandler(http.StripPrefix("/"+root, http.FileServer(http.FS(sub))))
}

// StaticDirHandler 用本地目录提供静态资源服务。开发模式(dev)用,
// 生产推荐 StaticFSHandler(embed.FS 不依赖运行时目录)。
//
// 注意:dir 路径是相对 server 启动时的工作目录;Docker 镜像里需要
// 把目录 COPY 进容器。
func StaticDirHandler(prefix, dir string) app.HandlerFunc {
	return adaptor.HertzHandler(http.StripPrefix(prefix, http.FileServer(http.Dir(dir))))
}
