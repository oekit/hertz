// hertz#569 回归：Responder 写帧与 pkg/sse Event.frame() 逐字节对齐——
//   - Event.Type 中的 CR/LF 按 pkg/sse #564 单行化为空格，不再触发上游
//     Writer 的 errTypeContainsCRLR 导致整个流断开（重连回放同一事件死循环）；
//   - Data 按 SSE 行终止符归一拆行，尾随行终止符产出的空 data 行不再被上游
//     Write 的 len(data)>0 循环吞掉。
package sse

import (
	"context"
	"testing"
	"time"

	pkgsse "github.com/oekit/pkg/sse"
)

func audit569Replay(events ...pkgsse.Event) pkgsse.ReplayFunc {
	return func(context.Context, uint64) []pkgsse.Event { return events }
}

func TestAudit569_ResponderTypeSanitizedNoStreamDrop(t *testing.T) {
	hub := pkgsse.NewHub()
	replay := audit569Replay(
		pkgsse.Event{ID: 1, Type: "evil\nid: 999", Data: "a"},
		pkgsse.Event{ID: 2, Type: "ok\rname", Data: "b"},
		pkgsse.Event{ID: 3, Type: "ok", Data: "c"},
	)
	addr, cleanup := startSSEServer(t, NewResponder(hub, replay, WithHeartbeat(time.Hour)).Serve)
	defer cleanup()
	resp, cancel, br := connectH(t, addr, nil)
	defer func() {
		cancel()
		_ = resp.Body.Close()
	}()
	wants := []string{
		expectFrame(1, "evil id: 999", "a"),
		expectFrame(2, "ok name", "b"),
		expectFrame(3, "ok", "c"),
	}
	for i, w := range wants {
		if got := readFrame(t, br); got != w {
			t.Fatalf("frame %d = %q, want %q", i+1, got, w)
		}
	}
}

func TestAudit569_ResponderDataTrailingEOLMatchesPkgSSE(t *testing.T) {
	hub := pkgsse.NewHub()
	events := []pkgsse.Event{
		{ID: 1, Data: "a\n"},
		{ID: 2, Data: "x\r\ny\r\n"},
		{ID: 3, Data: "p\rq\r"},
		{ID: 4, Data: "a\n\nb"},
		{ID: 5, Data: "\n"},
	}
	wants := []string{
		expectFrame(1, "", "a\n"),
		expectFrame(2, "", "x\ny\n"),
		expectFrame(3, "", "p\nq\n"),
		expectFrame(4, "", "a\n\nb"),
		expectFrame(5, "", "\n"),
	}
	addr, cleanup := startSSEServer(t, NewResponder(hub, audit569Replay(events...), WithHeartbeat(time.Hour)).Serve)
	defer cleanup()
	resp, cancel, br := connectH(t, addr, nil)
	defer func() {
		cancel()
		_ = resp.Body.Close()
	}()
	for i, w := range wants {
		if got := readFrame(t, br); got != w {
			t.Fatalf("frame %d = %q, want %q", i+1, got, w)
		}
	}
}
