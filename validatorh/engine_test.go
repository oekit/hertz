package validatorh

import (
	"context"
	"io"
	"net"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"github.com/oekit/authx/validator"
)

// 引擎级校验器接线回归（hertz v0.10.6 现役入口 WithCustomValidatorFunc）：
// 接线后**不经 validatorh helper** 的裸 c.BindAndValidate 调用点也按
// validate tag 校验、错误为 authx ValidationError——「宿主裸写 handler +
// 漏接线 = 静默走缺省 tagexpr（vd）语义」的跨源不一致正是本改造封堵的面。

type engineProbeIn struct {
	Name string `validate:"required"`
	Age  int    `validate:"gte=0"`
}

// TestEngineOptionValidatesRawBindAndValidate 真实 server + 真实 HTTP 往返
// （**刻意不用 ut.PerformRequest**：ut 不经引擎 binder，测不出引擎接线）：
// 裸 handler 的 c.BindAndValidate 在缺 Name 时应得到 authx ValidationError
// 结构化错误（required 未过），且错误可经 IsValidationError 程序化分类。
func TestEngineOptionValidatesRawBindAndValidate(t *testing.T) {
	// 预占一个空闲端口再释放（:0 的话 opt.Addr 不回填真实端口，测试拿不到）：
	lfree, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("pick port: %v", err)
	}
	port := lfree.Addr().(*net.TCPAddr).Port
	_ = lfree.Close()
	h := server.New(server.WithHostPorts("127.0.0.1:"+strconv.Itoa(port)), EngineOption())
	h.POST("/probe", func(_ context.Context, c *app.RequestContext) {
		var in engineProbeIn
		bindErr := c.BindAndValidate(&in) // 裸调用：不走 validatorh helper
		if bindErr != nil {
			if validator.IsValidationError(bindErr) {
				c.JSON(consts.StatusBadRequest, map[string]any{"kind": "validation", "err": bindErr.Error()})
				return
			}
			c.JSON(consts.StatusBadRequest, map[string]any{"kind": "bind", "err": bindErr.Error()})
			return
		}
		c.JSON(consts.StatusOK, map[string]any{"kind": "ok", "name": in.Name})
	})
	go h.Spin()
	client := &http.Client{Timeout: 5 * time.Second}
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if resp, postErr := client.Post(base+"/probe", "application/json", strings.NewReader(`{}`)); postErr == nil {
			_ = resp.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server 未在 5s 内就绪（addr=%q）", base)
		}
		time.Sleep(50 * time.Millisecond)
	}

	// 缺 required 字段：引擎校验生效（validate tag），结构化错误可分类。
	resp, err := client.Post(base+"/probe", "application/json", strings.NewReader(`{"age":3}`))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	body := readAll(t, resp)
	if resp.StatusCode != consts.StatusBadRequest {
		t.Fatalf("缺 required 应 400，got %d（body=%s）", resp.StatusCode, body)
	}
	if !strings.Contains(body, `"kind":"validation"`) {
		t.Fatalf("错误应被 IsValidationError 分类为 validation（body=%s）", body)
	}

	// 合法载荷：校验通过。
	resp2, err := client.Post(base+"/probe", "application/json", strings.NewReader(`{"name":"mimo","age":3}`))
	if err != nil {
		t.Fatalf("request2: %v", err)
	}
	defer resp2.Body.Close()
	body2 := readAll(t, resp2)
	if resp2.StatusCode != consts.StatusOK || !strings.Contains(body2, `"kind":"ok"`) {
		t.Fatalf("合法载荷应通过：status=%d body=%s", resp2.StatusCode, body2)
	}
	_ = h
}

func readAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(b)
}

// TestValidateStructUnboxesReflectValue 接口契约陷阱回归：hertz 的
// MakeValidatorFunc 闭包传入 ValidateStruct 的是 **reflect.Value 装箱**
// （binding/validator.go:82 `s.ValidateStruct(rv)`）——适配器必须先解箱
// 再校验，否则 reflect.ValueOf(嵌套) 把 reflect.Value 自身的 struct 当
// 校验目标，tag 校验恒通过（required 漏报，实测踩中）。
func TestValidateStructUnboxesReflectValue(t *testing.T) {
	v := engineProbeIn{Name: ""} // required 未满足
	// 模拟 MakeValidatorFunc 的传参形态：reflect.Value 装进 interface{}
	err := (authxStructValidator{}).ValidateStruct(reflect.ValueOf(&v))
	if err == nil {
		t.Fatal("reflect.Value 装箱形态必须被解包校验（required 漏报）")
	}
	if !strings.Contains(err.Error(), "Name") {
		t.Fatalf("应报 Name required：err=%v", err)
	}
	// 指针直传形态（普通调用方）同过
	err2 := (authxStructValidator{}).ValidateStruct(&v)
	if err2 == nil {
		t.Fatal("指针直传形态应同样报错")
	}
}
