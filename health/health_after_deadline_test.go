package health

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
)

// #556 回归：checker 在总超时之后、harvest 排空窗口（checkTimeout+100ms）
// 之前带着自己的真实硬失败返回——结果已收录，必须保留真实状态/文案，不得
// 被 ctx 状态改判成 "timeout"（verbose 下真实错误文案也不应被吞掉）。
func TestNewHealthHandler_CompletedAfterDeadlineKeepsRealFailure(t *testing.T) {
	realErr := errors.New("dial tcp 10.0.0.9:3306: connect: connection refused")
	slow := NamedChecker("db", func(ctx context.Context) error {
		time.Sleep(80 * time.Millisecond) // 总超时 30ms 之后、排空截止 130ms 之前返回
		return realErr
	})
	handler := NewHealthHandler(
		WithCheckers(slow),
		WithCheckTimeout(30*time.Millisecond),
		WithVerboseErrors(),
	)
	c := app.NewContext(0)
	handler(context.Background(), c)

	if c.Response.StatusCode() != consts.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", c.Response.StatusCode())
	}
	e := mustUnmarshalEnvelope(t, c.Response.Body())
	var data struct {
		Checks []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
			Error  string `json:"error"`
		} `json:"checks"`
	}
	if err := json.Unmarshal(e.Data, &data); err != nil {
		t.Fatalf("unmarshal data: %v (data=%s)", err, e.Data)
	}
	if len(data.Checks) != 1 {
		t.Fatalf("checks = %d, want 1", len(data.Checks))
	}
	if data.Checks[0].Status != "error" {
		t.Errorf("status = %q, want error", data.Checks[0].Status)
	}
	if data.Checks[0].Error != realErr.Error() {
		t.Errorf("error = %q, want %q (completed check must keep real failure, not be relabeled timeout)", data.Checks[0].Error, realErr.Error())
	}
}
