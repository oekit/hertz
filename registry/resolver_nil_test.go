package registry

import (
	"fmt"
	"strings"
	"testing"
)

// TestNewResolver_NilDiscovererPanics 钉住构造期 nil fail-fast（kitex#315 /
// hertz#414 口径回移漏掉的 registry/resolver.go 同族入口）：nil Discoverer 必须
// 在 NewResolver 当场 panic，而不是构造成功、等 lbcache 刷新 goroutine 调
// Resolve 时才裸 nil deref——后者堆栈离「传错了」的调用点很远，症状是
// 「启动期未知来源 panic」，与同包 NewRegistry（#219）、nns.NewResolver
// （#414）、kitex.NewResolver（#315）三处入口口径劈叉。
func TestNewResolver_NilDiscovererPanics(t *testing.T) {
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("NewResolver(nil) must panic at construction time")
		}
		if msg := fmt.Sprint(r); !strings.Contains(msg, "hertz: NewResolver requires non-nil discoverer") {
			t.Fatalf("panic = %q, want fail-fast message lenient: hertz: NewResolver requires non-nil discoverer", msg)
		}
	}()
	_ = NewResolver(nil)
}
