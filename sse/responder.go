package sse

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	pkgsse "github.com/oekit/pkg/sse"
)

// 本文件是 pkg/sse 应答器的 Hertz 传输薄壳（#302 确立内核复用，2026-11-29
// 治理收编完成薄壳化）：构造选项、缺省值与非法值判定单源委托
// github.com/oekit/pkg/sse——[ResponderOption] 即 [pkgsse.ResponderOption]
// 别名、装配经 [pkgsse.NewResponder]、心跳配置经其读出面取回。实时面、
// 取数面与游标/回放/去重内核直接复用 pkg/sse（v0.51.0 起导出
// ParseCursor/ReplaySince/Cursor），本包只补 Hertz 侧的三处传输差异——
// 游标头读取、帧写出与写失败断开检测。帧序列化、心跳与慢消费者自愈语义
// 与 pkg/sse 逐条对齐（帧字节一致，见各处注记）。
//
// 用法（端点接入 ≤10 行）：
//
//	hub := pkgsse.NewHub()
//	replay := func(ctx context.Context, after uint64) []pkgsse.Event { return db.EventsAfter(ctx, after) }
//	resp := sse.NewResponder(hub, replay)
//	h.GET("/api/v1/task/runs/stream", resp.Serve)
//
//	// 事件落库成功后广播实时面（ID 由宿主单调递增分配）：
//	hub.Emit(pkgsse.Event{ID: next, Type: "run.step", Data: string(json)})

// Responder SSE 游标回放应答器（Hertz 形态）：一条连接承担「响应头四件套
// → 订阅先于回放 → 按事件 ID 幂等跳帧 → 心跳注释帧保活 → 断开即退订」
// 全套语义，与 pkg/sse.Responder 同一契约、同一内核（pkg/sse.Source +
// pkg/sse.ReplayFunc），差异仅在传输适配（#302）。构造经 [pkgsse.NewResponder]
// 单源完成——nil 校验、缺省心跳配置与选项应用不在本包另写一份。
//
// 断开检测口径：Hertz HTTP/1 引擎传给 handler 的 ctx 不随客户端断开取消，
// 断开由**写失败**发现（每帧/每次心跳都 flush，死连接在下一个心跳间隔内
// 暴露）——defer cancel 退订，Hub 不留死订阅。也因此本包不设 pkg/sse 的
// ctx 感知回放入口：pkg/sse 的 ReplayFunc 唯一形态即收到 handler ctx；原生
// Hertz 引擎的 handler ctx 不随客户端断开取消，该 ctx 仍原样传入（宿主可
// 在自己的 ctx 上挂超时/取消）。
type Responder struct {
	src       pkgsse.Source
	replay    pkgsse.ReplayFunc
	heartbeat time.Duration
	comment   string
}

// ResponderOption Responder 的构造选项——[pkgsse.ResponderOption] 的类型
// 别名（2026-11-29 收编）：选项定义与校验单源于 pkg/sse，两侧选项可互换
// （同一底层函数类型）。⚠ 底层身份随收编变为 func(*pkgsse.Responder)：
// 自定义选项的接收参数写 `func(r *pkgsse.Responder)` 即可（同型迁移，
// 签名面不变）。
type ResponderOption = pkgsse.ResponderOption

// WithHeartbeat 覆盖心跳间隔（缺省 [pkgsse.DefaultHeartbeat] 15s）。非正数
// panic（构造期 fail-fast，仓规总则①）。实现单源委托 [pkgsse.WithHeartbeat]
// ——校验只在 pkg/sse 一份。
func WithHeartbeat(d time.Duration) ResponderOption { return pkgsse.WithHeartbeat(d) }

// WithHeartbeatComment 覆盖心跳注释帧文案（缺省 [pkgsse.DefaultHeartbeatComment]
// 即 `: keepalive`）。必须是冒号开头的单行注释——SSE 里冒号开头才是客户端
// 忽略的注释帧，非注释形态会被 EventSource 当事件解析。非法值 panic
// （构造期 fail-fast）。实现单源委托 [pkgsse.WithHeartbeatComment]。
func WithHeartbeatComment(comment string) ResponderOption {
	return pkgsse.WithHeartbeatComment(comment)
}

// NewResponder 建立应答器。src 为实时面（[pkgsse.Hub] 或宿主自有
// [pkgsse.Source] 实现），replay 为取数面；二者 nil panic（构造期 fail-fast，
// 仓规总则①）。装配与校验单源委托 [pkgsse.NewResponder]，再经其配置读出面
// （[pkgsse.Responder.Heartbeat]/[pkgsse.Responder.HeartbeatComment]）取回
// 应用选项后的心跳配置，驱动本传输的写帧/心跳循环——本包不留第二份缺省值。
//
// 保活缺省与 [NewStream] 不同（#515）：本构造器带缺省 15s 心跳注释帧
// （WithHeartbeat 可调），NewStream 无心跳——差异说明见包文档
// 「保活缺省差异」节。
func NewResponder(src pkgsse.Source, replay pkgsse.ReplayFunc, opts ...ResponderOption) *Responder {
	core := pkgsse.NewResponder(src, replay, opts...) // nil 校验 + 缺省 + 选项应用：单源
	return &Responder{
		src:       src,
		replay:    replay,
		heartbeat: core.Heartbeat(),
		comment:   core.HeartbeatComment(),
	}
}

// Serve 应答一条 SSE 流（app.HandlerFunc 形态，直接挂路由：
// h.GET("/stream", resp.Serve)）。游标取 `Last-Event-ID` 请求头（EventSource
// 重连自动携带；缺省 0 = 全量回放；非法值 400，fail-closed——非法游标多半
// 是客户端 bug，静默按 0 全量回放会放大成一次昂贵的误回放）。
//
// 与 pkg/sse.Responder 的口径差异只有一处：Hertz 的流式 Writer 无「只冲头
// 不带体」的 API，响应头随首帧（回放首帧或首个心跳）一并发出。
func (r *Responder) Serve(ctx context.Context, c *app.RequestContext) {
	// 游标判定与 pkg/sse.Responder 共用同一导出面 ParseCursor（非法游标
	// fail-closed 400；缺省 0 = 全量回放）。
	cursor, ok := pkgsse.ParseCursor(string(c.GetHeader("Last-Event-ID")))
	if !ok {
		c.String(consts.StatusBadRequest, "Last-Event-ID 必须是无符号整数\n")
		return
	}

	// SSE 应答头四件套（与 pkg/sse.setHeaders 同口径；官方 NewStream 随后
	// 复设其中 Content-Type/Cache-Control 为同值，其余两件由此处补齐）。
	h := &c.Response.Header
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	c.Response.SetStatusCode(consts.StatusOK)

	stream := NewStream(c)
	defer func() { _ = stream.Close() }()

	// 订阅先于回放（核心不变量，与 pkg/sse 同）：先拿实时面通道，再查
	// 窗口——缝隙归零，重叠部分靠幂等跳帧去重。
	frames, cancel := r.src.Subscribe()
	defer cancel()

	// 回放/去重内核与 net/http Responder 共用 ReplaySince + Cursor：
	// 防御性跳过窗口内乱序/越界帧，游标停在已回放最大 ID。
	backlog, cur := pkgsse.ReplaySince(ctx, cursor, r.replay)
	for _, e := range backlog {
		if err := writeEvent(stream, e); err != nil {
			return
		}
	}

	// 心跳注释帧：空闲保活，防中间层掐流（语义见 pkg/sse 包文档）。
	ticker := time.NewTicker(r.heartbeat)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return // 引擎包装了可取消 ctx 时提前收尾（原生引擎不触发）
		case <-ticker.C:
			if err := writeHeartbeat(stream, r.comment); err != nil {
				return
			}
		case e, ok := <-frames:
			if !ok {
				return // Hub Close 或慢消费者掉队断流：客户端带游标重连补窗
			}
			if !cur.Accept(e) {
				continue // 订阅/回放重叠去重：同 ID 只写一次
			}
			if err := writeEvent(stream, e); err != nil {
				return
			}
		}
	}
}

// writeEvent 按 SSE 文本协议写出一帧：id/event/data 各一行、数据多行拆分、
// 空行结尾（事件分帧符）——经官方 Writer 产出的帧字节与 pkg/sse Event.frame
// 一致。空 Data 传单字节 '\n'（#229 口径）：上游 Writer 对零长度 data 一个
// 字节都不写（无 data 行 ⇒ 事件不被派发），'\n' 恰好拆出一行空值 data: 字段，
// 与 pkg/sse 对空 Data 写 "data: " 行的形态对齐。
func writeEvent(s *Stream, e pkgsse.Event) error {
	return s.SendRaw(strconv.FormatUint(e.ID, 10), sanitizeEventType(e.Type), []byte(serializeEventData(e.Data)))
}

// sanitizeEventType 与 pkg/sse sanitizeEventType（#564）同口径：把 event 类型
// 里的 CR/LF 替换为空格，保证 event: 帧恒为单行、数据无法注入额外 SSE 字段。
// 上游 Hertz Writer.Write 对含 CR/LF 的 Type 直接返回 errTypeContainsCRLR，
// 此前单条坏 Type 事件令 writeEvent 报错、Serve 返回断流；客户端带游标重连
// 回放同一条事件再次断流，形成死循环——pkg/sse 则单行化后继续投递。
func sanitizeEventType(typ string) string {
	if !strings.ContainsAny(typ, "\r\n") {
		return typ
	}
	b := []byte(typ)
	for i, c := range b {
		if c == '\r' || c == '\n' {
			b[i] = ' '
		}
	}
	return string(b)
}

// serializeEventData 把 Data 转成上游 Writer 可逐行还原出与 pkg/sse
// Event.frame 相同帧字节的载荷：CRLF/CR/LF 归一为 LF 拆行；上游 Write 的
// 拆行循环条件是 len(data) > 0，数据以行终止符结尾时会吞掉最后那条空
// data 行（pkg/sse splitEventData 会产出空行），故归一后尾随 LF 需多补一个
// LF 让它被扫成一条空 data 行。空 Data 仍传单字节 LF（#229 口径：空值
// data: 行让事件可派发）。
func serializeEventData(data string) string {
	if data == "" {
		return "\n"
	}
	data = strings.ReplaceAll(data, "\r\n", "\n")
	data = strings.ReplaceAll(data, "\r", "\n")
	if strings.HasSuffix(data, "\n") {
		data += "\n"
	}
	return data
}

// writeHeartbeat 写一帧心跳注释。官方 Writer.WriteComment 自带冒号前缀且
// 不写分帧空行——先写注释行（入参去前导冒号），再补一个空事件帧（"\n"）
// 作分帧符，线上字节与 pkg/sse 的 `comment + "\n\n"` 一致。
func writeHeartbeat(s *Stream, comment string) error {
	if err := s.WriteComment(strings.TrimPrefix(comment, ":")); err != nil {
		return err
	}
	return s.Write(&Event{})
}
