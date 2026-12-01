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
