package health

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestHarvestTimed_DrainBeforeTimeoutLabel（bootstrap#254 同款回归，hertz/health
// 移植面）：deadline 与结果通道同时就绪时，修复前 select 抢到 timer 分支会把
// 已投递的完成结果误杀成 "timeout"（成功 check 假摘流）；修复后必须先排空
// 再补记——真实结果永远胜出。收割前两者已同时就绪是最恶劣的交错，修后行为
// 是确定的：跑多少轮都不允许出现 "timeout" 标签。
func TestHarvestTimed_DrainBeforeTimeoutLabel(t *testing.T) {
	checkers := []*Checker{
		NamedChecker("ok-a", func(ctx context.Context) error { return nil }),
		NamedChecker("ok-b", func(ctx context.Context) error { return nil }),
		NamedChecker("degraded", func(ctx context.Context) error { return Degraded(errors.New("slow dependency")) }),
	}
	for iter := 0; iter < 200; iter++ {
		results := make([]CheckResult, len(checkers))
		filled := make([]bool, len(checkers))
		ch := make(chan indexedResult, len(checkers))
		for i, ck := range checkers {
			status, _ := checkResultStatus(ck.check(context.Background()), false, false)
			ch <- indexedResult{idx: i, res: CheckResult{Name: ck.Name, Status: status}}
		}
		deadline := make(chan time.Time)
		close(deadline) // 与 ch 同时就绪：最恶劣交错

		harvestTimed(checkers, results, filled, ch, deadline)

		for i, res := range results {
			if res.Name != checkers[i].Name || res.Status == StatusError {
				t.Fatalf("iter %d: check %q 被误杀: status=%v error=%q（修复前 select 竞态：抢到 timer 分支直接补记 timeout）", iter, checkers[i].Name, res.Status, res.Error)
			}
		}
	}
}

// TestHarvestTimed_RealTimeoutStillLabeled：排空只救「已到齐」的结果——
// 未返回的 checker 仍须补记 timeout（硬截止语义不变）。
func TestHarvestTimed_RealTimeoutStillLabeled(t *testing.T) {
	checkers := []*Checker{
		NamedChecker("done", func(ctx context.Context) error { return nil }),
		NamedChecker("stuck", func(ctx context.Context) error { return nil }),
	}
	results := make([]CheckResult, len(checkers))
	filled := make([]bool, len(checkers))
	ch := make(chan indexedResult, len(checkers))
	ch <- indexedResult{idx: 0, res: CheckResult{Name: "done", Status: StatusOK}}
	deadline := make(chan time.Time)
	close(deadline)

	harvestTimed(checkers, results, filled, ch, deadline)

	if results[0].Status != StatusOK {
		t.Fatalf("已完成 check 被误杀: %+v", results[0])
	}
	if results[1].Status != StatusError || results[1].Error != "timeout" {
		t.Fatalf("未返回 check 未补记 timeout: %+v", results[1])
	}
}

// TestHarvestTimed_NilDeadlineWaitsAll 钉住 checkTimeout<=0 路径：deadline
// 传 nil（无超时）时经同一收割单源收满全部结果才返回、绝不补记 timeout
// （第七轮审计 Lane3 条目6 收编后该路径改走 harvestTimed，语义与原
// wg.Wait + 逐条读取一致）。
func TestHarvestTimed_NilDeadlineWaitsAll(t *testing.T) {
	checkers := []*Checker{
		NamedChecker("a", func(ctx context.Context) error { return nil }),
		NamedChecker("b", func(ctx context.Context) error { return nil }),
	}
	results := make([]CheckResult, len(checkers))
	filled := make([]bool, len(checkers))
	ch := make(chan indexedResult, len(checkers))
	// 乱序投递：idx=1 先到，钉住 deliver 按 idx 落位（而非到达顺序）
	ch <- indexedResult{idx: 1, res: CheckResult{Name: "b", Status: StatusOK}}
	ch <- indexedResult{idx: 0, res: CheckResult{Name: "a", Status: StatusDegraded, Error: "check degraded"}}

	harvestTimed(checkers, results, filled, ch, nil)

	for i, ck := range checkers {
		if !filled[i] {
			t.Fatalf("nil deadline 必须收满全部结果, filled=%v", filled)
		}
		if results[i].Name != ck.Name {
			t.Fatalf("results[%d] 落位错误: %+v（应按 idx 而非到达顺序）", i, results[i])
		}
		if results[i].Status == StatusError {
			t.Fatalf("nil deadline 下不得补记 timeout: %+v", results[i])
		}
	}
	if results[0].Status != StatusDegraded {
		t.Errorf("degraded 结果须原样保留: %+v", results[0])
	}
}
