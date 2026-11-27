package service

import (
	"testing"
	"time"

	"xbt2/server/internal/config"
)

func newTestSigner(cfg config.AutoSignConfig) *AutoSigner {
	if cfg.IntervalSeconds == 0 {
		cfg.IntervalSeconds = 30
	}
	if cfg.Days == nil {
		cfg.Days = []int{1, 2, 3, 4, 5}
	}
	if cfg.StartLeadMinutes == 0 {
		cfg.StartLeadMinutes = 5
	}
	if cfg.StartLagMinutes == 0 {
		cfg.StartLagMinutes = 10
	}
	if cfg.EndLeadMinutes == 0 {
		cfg.EndLeadMinutes = 5
	}
	if cfg.EndLagMinutes == 0 {
		cfg.EndLagMinutes = 10
	}
	if len(cfg.Periods) == 0 {
		cfg.Periods = config.DefaultPeriods()
	}
	return &AutoSigner{cfg: cfg}
}

func at(weekday time.Weekday, hh, mm int) time.Time {
	// 2026-11-30 是周一
	base := time.Date(2026, 11, 30, hh, mm, 0, 0, time.Local)
	return base.AddDate(0, 0, int(weekday)-1)
}

func TestWindowAtPeriodStart(t *testing.T) {
	a := newTestSigner(config.AutoSignConfig{})
	cases := []struct {
		name string
		t    time.Time
		want string
	}{
		{"上课前5分钟", at(time.Monday, 8, 25), "第1节/start"},
		{"上课准点", at(time.Monday, 8, 30), "第1节/start"},
		{"上课后10分钟边界", at(time.Monday, 8, 40), "第1节/start"},
		{"上课后11分钟已过窗", at(time.Monday, 8, 41), ""},
		{"第3节上课前3分钟", at(time.Tuesday, 13, 27), "第3节/start"},
		{"第5节上课准点", at(time.Wednesday, 18, 30), "第5节/start"},
	}
	for _, c := range cases {
		got := ""
		if w := a.windowAt(c.t); w != nil {
			got = w.Name + "/" + w.Phase
		}
		if got != c.want {
			t.Errorf("%s: 期望 %q 实际 %q", c.name, c.want, got)
		}
	}
}

func TestWindowAtPeriodEnd(t *testing.T) {
	a := newTestSigner(config.AutoSignConfig{})
	cases := []struct {
		name string
		t    time.Time
		want string
	}{
		{"下课前5分钟", at(time.Monday, 9, 55), "第1节/end"},
		{"下课准点", at(time.Monday, 10, 0), "第1节/end"},
		{"下课10分钟边界", at(time.Monday, 10, 10), "第1节/end"},
		{"紧接着的第2节预热窗", at(time.Monday, 10, 12), "第2节/start"},
		{"课中不触发", at(time.Monday, 11, 0), ""},
		{"第2节下课", at(time.Friday, 11, 44), "第2节/end"},
	}
	for _, c := range cases {
		got := ""
		if w := a.windowAt(c.t); w != nil {
			got = w.Name + "/" + w.Phase
		}
		if got != c.want {
			t.Errorf("%s: 期望 %q 实际 %q", c.name, c.want, got)
		}
	}
}

func TestWindowAtWeekendIgnored(t *testing.T) {
	a := newTestSigner(config.AutoSignConfig{})
	if w := a.windowAt(at(time.Saturday, 8, 30)); w != nil {
		t.Fatalf("周六不该触发, 实际 %v", w)
	}
	if w := a.windowAt(at(time.Sunday, 13, 30)); w != nil {
		t.Fatalf("周日不该触发, 实际 %v", w)
	}
}

func TestWindowAtCustomSchedule(t *testing.T) {
	a := newTestSigner(config.AutoSignConfig{
		Days:             []int{6},
		StartLeadMinutes: 10,
		StartLagMinutes:  5,
		EndLeadMinutes:   10,
		EndLagMinutes:    5,
		Periods:          []config.PeriodConfig{{Name: "周末课", Start: "19:00", End: "20:30"}},
	})
	if w := a.windowAt(at(time.Saturday, 18, 50)); w == nil || w.Name != "周末课" {
		t.Fatalf("周六自定义课表应命中, 实际 %v", w)
	}
	if w := a.windowAt(at(time.Saturday, 18, 49)); w != nil {
		t.Fatalf("提前 11 分钟不该命中, 实际 %v", w)
	}
	if w := a.windowAt(at(time.Monday, 18, 50)); w != nil {
		t.Fatalf("自定义后周一不该命中, 实际 %v", w)
	}
}

func TestNextWindow(t *testing.T) {
	a := newTestSigner(config.AutoSignConfig{})
	next, ok := a.nextWindow(at(time.Monday, 9, 0))
	if !ok || next == "" {
		t.Fatalf("应能算出下一个窗口, 实际 ok=%v next=%q", ok, next)
	}
}

func TestPickSignTarget(t *testing.T) {
	now := int64(1_800_000_000_000)
	signAct := discoveredActivity{id: 100, name: "签到", courseID: 1, classID: 2}

	cases := []struct {
		name   string
		act    discoveredActivity
		phase  string
		wantID int64
		wantOK bool
	}{
		{"上课阶段做签到", signAct, "start", 100, true},
		{"上课阶段跳过名字带签退的活动", discoveredActivity{id: 101, name: "签退", nameHasSignOut: true}, "start", 0, false},
		{"下课阶段无签退不动", signAct, "end", 0, false},
		{"下课阶段有 signOutId 但未到发布时间", discoveredActivity{id: 100, hasSignOff: true, signOutID: 200, signOutPublishMS: now + 60_000}, "end", 0, false},
		{"下课阶段 signOutId 已发布", discoveredActivity{id: 100, hasSignOff: true, signOutID: 200, signOutPublishMS: now - 1}, "end", 200, true},
		{"下课阶段 signOutId 无发布时间按已发布处理", discoveredActivity{id: 100, hasSignOff: true, signOutID: 200}, "end", 200, true},
		{"下课阶段回退: 活动本身是签退", discoveredActivity{id: 300, name: "签退", nameHasSignOut: true}, "end", 300, true},
		{"手动触发按签到处理", signAct, "manual", 100, true},
	}
	for _, c := range cases {
		gotID, gotOK := pickSignTarget(c.act, c.phase, now)
		if gotID != c.wantID || gotOK != c.wantOK {
			t.Errorf("%s: 期望 (%d,%v) 实际 (%d,%v)", c.name, c.wantID, c.wantOK, gotID, gotOK)
		}
	}
}