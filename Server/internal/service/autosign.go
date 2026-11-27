package service

import (
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"xbt2/server/internal/config"
	"xbt2/server/internal/model"
	"xbt2/server/internal/xxt"
)

// SourceAuto 自动任务签到(用于 sign_records.source_uid)
const SourceAuto int64 = -2

type PeriodView struct {
	Name  string `json:"name"`
	Start string `json:"start"`
	End   string `json:"end"`
}

type AutoSignStatus struct {
	Enabled     bool         `json:"enabled"`
	IntervalSec int          `json:"interval_seconds"`
	Days        []int        `json:"days"`
	Periods     []PeriodView `json:"periods"`
	Window      string       `json:"window"`
	Phase       string       `json:"phase"`
	NextWindow  string       `json:"next_window"`
	LastRunAt   string       `json:"last_run_at"`
	LastSummary *ScanSummary `json:"last_summary,omitempty"`
	Targets     int          `json:"whitelist_targets"`
	Courses     int          `json:"selected_courses"`
}

type ScanResultItem struct {
	ActivityID int64  `json:"activity_id"`
	Name       string `json:"name"`
	SignType   int    `json:"sign_type"`
	Message    string `json:"message"`
}

type ScanSummary struct {
	At         string           `json:"at"`
	Window     string           `json:"window"`
	Phase      string           `json:"phase"`
	Activities int              `json:"activities"`
	Targets    int              `json:"targets"`
	Courses    int              `json:"selected_courses"`
	Executed   int              `json:"executed"`
	Already    int              `json:"already_signed"`
	Failed     int              `json:"failed"`
	Skipped    int              `json:"skipped"`
	Items      []ScanResultItem `json:"items"`
}

// AutoSigner 在课表时间窗内定时扫描已选课程并自动签到
// PendingActivity 需要人工提供签到码/手势码的活动
type PendingActivity struct {
	ActivityID int64  `json:"activity_id"`
	Name       string `json:"name"`
	SignType   int    `json:"sign_type"`
	CourseID   int64  `json:"course_id"`
	ClassID    int64  `json:"class_id"`
	Window     string `json:"window"`
	Phase      string `json:"phase"`
	FirstSeen  string `json:"first_seen"`
	expireAt   time.Time
}

type AutoSigner struct {
	db      *gorm.DB
	xxt     *xxt.Client
	cc      *CredentialCrypto
	sign    *SignService
	cfg     config.AutoSignConfig
	mu      sync.Mutex
	last    *ScanSummary
	pending map[int64]*PendingActivity
	start   time.Time
}

func NewAutoSigner(db *gorm.DB, xxtClient *xxt.Client, cc *CredentialCrypto, signSvc *SignService, cfg config.AutoSignConfig) *AutoSigner {
	return &AutoSigner{db: db, xxt: xxtClient, cc: cc, sign: signSvc, cfg: cfg, start: time.Now(), pending: map[int64]*PendingActivity{}}
}

// Start 启动后台循环(未启用时只记录日志)
func (a *AutoSigner) Start() {
	if !a.cfg.Enabled {
		log.Printf("[autosign] 未启用(auto_sign.enabled=false)")
		return
	}
	log.Printf("[autosign] 已启用: 每 %ds 扫描, 周一~周五 %d 节课, 白名单内账号自动签到",
		a.cfg.IntervalSeconds, len(a.cfg.Periods))
	go func() {
		ticker := time.NewTicker(time.Duration(a.cfg.IntervalSeconds) * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			a.Tick(time.Now())
		}
	}()
}

// Tick 每次定时器触发时调用: 只有在时间窗内才真正扫描
func (a *AutoSigner) Tick(now time.Time) {
	win := a.windowAt(now)
	if win == nil {
		return
	}
	a.Scan(now, win)
}

// RunNow 手动触发一次扫描(忽略时间窗)
func (a *AutoSigner) RunNow() ScanSummary {
	now := time.Now()
	win := a.windowAt(now)
	if win == nil {
		win = &windowInfo{Name: "手动触发", Phase: "manual"}
	}
	return a.Scan(now, win)
}

// Scan 扫描选中课程并对白名单内账号执行签到
func (a *AutoSigner) Scan(now time.Time, win *windowInfo) ScanSummary {
	a.mu.Lock()
	defer a.mu.Unlock()

	sum := ScanSummary{
		At:     now.Format("2006-01-02 15:04:05"),
		Window: win.Name,
		Phase:  win.Phase,
		Items:  make([]ScanResultItem, 0, 4),
	}

	targets := a.targets()
	sum.Targets = len(targets)
	if len(targets) == 0 {
		a.last = &sum
		return sum
	}

	courses := a.selectedCourses()
	sum.Courses = len(courses)
	if len(courses) == 0 {
		a.last = &sum
		return sum
	}

	found := a.discover(courses)
	sum.Activities = len(found)

	nowMS := now.UnixMilli()
	for _, act := range found {
		item := ScanResultItem{ActivityID: act.id, Name: act.name, SignType: act.signType}

		// 上课阶段只做签到, 下课阶段只做签退(签退是独立活动 signOutId)
		targetID, ok := pickSignTarget(act, win.Phase, nowMS)
		if !ok {
			sum.Skipped++
			continue
		}
		if targetID != act.id {
			item.ActivityID = targetID
			item.Name = act.name + "(签退)"
		}

		// 需要人工输入的类型: 挂到待处理队列, 由管理员填码后统一执行
		switch act.signType {
		case xxt.SignGesture, xxt.SignCode:
			a.pushPending(act, win)
			item.Message = "已加入待人工(需手势码/签到码)"
			sum.Skipped++
			sum.Items = append(sum.Items, item)
			continue
		case xxt.SignQRCode:
			a.pushPending(act, win)
			item.Message = "已加入待人工(需扫码)"
			sum.Skipped++
			sum.Items = append(sum.Items, item)
			continue
		}

		for _, t := range targets {
			res := a.sign.ExecuteOne(SourceAuto, ExecuteSignRequest{
				ActivityID:   targetID,
				TargetUID:    t,
				SignType:     act.signType,
				CourseID:     act.courseID,
				ClassID:      act.classID,
				IfRefreshEWM: act.ifRefreshEWM,
				Special:      map[string]interface{}{},
			})
			switch {
			case res.Success && res.AlreadySigned:
				sum.Already++
			case res.Success:
				sum.Executed++
			default:
				sum.Failed++
				item.Message = res.Message
			}
		}
		if item.Message == "" {
			item.Message = "已处理"
		}
		sum.Items = append(sum.Items, item)
	}

	a.last = &sum
	if sum.Executed > 0 || sum.Failed > 0 {
		log.Printf("[autosign] %s/%s 活动=%d 目标=%d 成功=%d 已签=%d 失败=%d",
			sum.Window, sum.Phase, sum.Activities, sum.Targets, sum.Executed, sum.Already, sum.Failed)
	}
	return sum
}

// pickSignTarget 根据阶段给出真正要提交的活动 id:
//   start -> 签到活动本身(名字里带"签退"的活动跳过)
//   end   -> 已发布的 signOutId; 若没有 signOutId 但活动本身就叫签退, 则用它自己
//   manual/其它 -> 签到活动本身
func pickSignTarget(act discoveredActivity, phase string, nowMS int64) (int64, bool) {
	switch phase {
	case "start":
		if act.nameHasSignOut {
			return 0, false
		}
		return act.id, true
	case "end":
		if act.hasSignOff && (act.signOutPublishMS == 0 || nowMS >= act.signOutPublishMS) {
			return act.signOutID, true
		}
		if act.nameHasSignOut {
			return act.id, true
		}
		return 0, false
	default:
		return act.id, true
	}
}

const pendingTTL = 40 * time.Minute

// pushPending 记录需要人工码的活动(调用方需持有 a.mu)
func (a *AutoSigner) pushPending(act discoveredActivity, win *windowInfo) {
	now := time.Now()
	for id, p := range a.pending {
		if now.After(p.expireAt) {
			delete(a.pending, id)
		}
	}
	if _, ok := a.pending[act.id]; ok {
		return
	}
	a.pending[act.id] = &PendingActivity{
		ActivityID: act.id,
		Name:       act.name,
		SignType:   act.signType,
		CourseID:   act.courseID,
		ClassID:    act.classID,
		Window:     win.Name,
		Phase:      win.Phase,
		FirstSeen:  now.Format("15:04:05"),
		expireAt:   now.Add(pendingTTL),
	}
}

// Pending 返回当前待人工处理的活动
func (a *AutoSigner) Pending() []PendingActivity {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	out := make([]PendingActivity, 0, len(a.pending))
	for id, p := range a.pending {
		if now.After(p.expireAt) {
			delete(a.pending, id)
			continue
		}
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ActivityID > out[j].ActivityID })
	return out
}

// ManualSubmit 人工补充签到码后, 对白名单账号批量执行
func (a *AutoSigner) ManualSubmit(activityID int64, signCode string) (ScanSummary, error) {
	a.mu.Lock()
	p, ok := a.pending[activityID]
	if ok {
		delete(a.pending, activityID)
	}
	a.mu.Unlock()
	if !ok {
		return ScanSummary{}, fmt.Errorf("该活动不在待处理队列(可能已过期或已完成)")
	}
	if p.SignType == xxt.SignQRCode {
		return ScanSummary{}, fmt.Errorf("二维码签到请用扫码页面执行(需要 enc/c)")
	}
	signCode = strings.TrimSpace(signCode)
	needCode := p.SignType == xxt.SignGesture || p.SignType == xxt.SignCode
	if needCode && signCode == "" {
		return ScanSummary{}, fmt.Errorf("该活动需要签到码/手势码")
	}

	targets := a.targets()
	sum := ScanSummary{
		At:      time.Now().Format("2006-01-02 15:04:05"),
		Window:  p.Window,
		Phase:   p.Phase,
		Targets: len(targets),
		Items:   make([]ScanResultItem, 0, 1),
	}
	item := ScanResultItem{ActivityID: p.ActivityID, Name: p.Name, SignType: p.SignType}
	special := map[string]interface{}{}
	if signCode != "" {
		special["sign_code"] = signCode
	}
	for _, t := range targets {
		res := a.sign.ExecuteOne(SourceAuto, ExecuteSignRequest{
			ActivityID: p.ActivityID,
			TargetUID:  t,
			SignType:   p.SignType,
			CourseID:   p.CourseID,
			ClassID:    p.ClassID,
			Special:    special,
		})
		switch {
		case res.Success && res.AlreadySigned:
			sum.Already++
		case res.Success:
			sum.Executed++
		default:
			sum.Failed++
			item.Message = res.Message
		}
	}
	if item.Message == "" {
		item.Message = "已处理"
	}
	sum.Items = append(sum.Items, item)
	a.last = &sum
	log.Printf("[autosign] 人工提交 active=%d 类型=%d 目标=%d 成功=%d 失败=%d",
		p.ActivityID, p.SignType, sum.Targets, sum.Executed, sum.Failed)
	return sum, nil
}

const settingKeyDays = "auto_sign.days"

// Days 当前生效的星期(1=周一 ... 7=周日): 数据库里有就用数据库, 否则用 config
func (a *AutoSigner) Days() []int {
	if a.db == nil {
		return a.cfg.Days
	}
	var row model.AppSetting
	if err := a.db.Where("key = ?", settingKeyDays).Take(&row).Error; err == nil && strings.TrimSpace(row.Value) != "" {
		if days, ok := parseDays(row.Value); ok {
			return days
		}
	}
	return a.cfg.Days
}

// SetDays 运行时修改星期并落库(重启后仍生效)
func (a *AutoSigner) SetDays(days []int) ([]int, error) {
	clean := make([]int, 0, len(days))
	seen := map[int]bool{}
	for _, d := range days {
		if d < 1 || d > 7 || seen[d] {
			continue
		}
		seen[d] = true
		clean = append(clean, d)
	}
	if len(clean) == 0 {
		return nil, fmt.Errorf("至少要选一天(1=周一 ... 7=周日)")
	}
	sort.Ints(clean)
	parts := make([]string, 0, len(clean))
	for _, d := range clean {
		parts = append(parts, strconv.Itoa(d))
	}
	value := strings.Join(parts, ",")
	row := model.AppSetting{Key: settingKeyDays, Value: value}
	if err := a.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&row).Error; err != nil {
		return nil, err
	}
	a.cfg.Days = clean
	return clean, nil
}

func parseDays(text string) ([]int, bool) {
	fields := strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' || r == ';' })
	out := make([]int, 0, len(fields))
	for _, f := range fields {
		v, err := strconv.Atoi(strings.TrimSpace(f))
		if err != nil || v < 1 || v > 7 {
			return nil, false
		}
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

func (a *AutoSigner) Status() AutoSignStatus {
	a.mu.Lock()
	defer a.mu.Unlock()

	periods := make([]PeriodView, 0, len(a.cfg.Periods))
	for _, p := range a.cfg.Periods {
		periods = append(periods, PeriodView{Name: p.Name, Start: p.Start, End: p.End})
	}
	st := AutoSignStatus{
		Enabled:     a.cfg.Enabled,
		IntervalSec: a.cfg.IntervalSeconds,
		Days:        a.Days(),
		Periods:     periods,
		Targets:     len(a.targets()),
		Courses:     len(a.selectedCourses()),
	}
	now := time.Now()
	if win := a.windowAt(now); win != nil {
		st.Window, st.Phase = win.Name, win.Phase
	}
	if next, ok := a.nextWindow(now); ok {
		st.NextWindow = next
	}
	if a.last != nil {
		st.LastRunAt = a.last.At
		st.LastSummary = a.last
	}
	return st
}

// ---------- 内部 ----------

type windowInfo struct {
	Name  string
	Phase string
}

type discoveredActivity struct {
	id           int64
	name         string
	courseID     int64
	classID      int64
	signType     int
	ifRefreshEWM bool

	// 签退信息来自 getPPTActiveInfo
	hasSignOff       bool
	signOutID        int64
	signOutPublishMS int64 // 0 = 未知/已发布
	nameHasSignOut   bool
}

// targets 白名单内且已登录过的账号 uid
func (a *AutoSigner) targets() []int64 {
	var rows []struct{ UID int64 }
	err := a.db.Table("users u").
		Select("u.uid").
		Joins("join whitelists w on w.mobile = u.mobile").
		Where("w.permission >= 1 and u.uid > 0").
		Order("u.uid asc").
		Scan(&rows).Error
	if err != nil {
		log.Printf("[autosign] 查询白名单失败: %v", err)
		return nil
	}
	out := make([]int64, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.UID)
	}
	return out
}

type selectedCourse struct {
	UserUID  int64
	CourseID int64
	ClassID  int64
}

func (a *AutoSigner) selectedCourses() []selectedCourse {
	var rows []selectedCourse
	err := a.db.Table("user_courses").
		Select("user_uid, course_id, class_id").
		Where("is_selected = true").
		Group("user_uid, course_id, class_id").
		Scan(&rows).Error
	if err != nil {
		log.Printf("[autosign] 查询选中课程失败: %v", err)
		return nil
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].CourseID == rows[j].CourseID {
			return rows[i].ClassID < rows[j].ClassID
		}
		return rows[i].CourseID < rows[j].CourseID
	})
	// 同一门课只留一个扫描账号
	seen := map[string]struct{}{}
	out := rows[:0]
	for _, r := range rows {
		key := fmt.Sprintf("%d/%d", r.CourseID, r.ClassID)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, r)
	}
	return out
}

// discover 用课程归属账号逐个拉活动, 汇总去重
func (a *AutoSigner) discover(courses []selectedCourse) []discoveredActivity {
	seen := map[int64]discoveredActivity{}
	order := make([]int64, 0, 8)

	for _, c := range courses {
		mobile, password, err := a.credentials(c.UserUID)
		if err != nil {
			continue
		}
		actives, err := a.xxt.GetActives(mobile, password, c.CourseID, c.ClassID)
		if err != nil {
			log.Printf("[autosign] 拉活动失败 course=%d class=%d: %v", c.CourseID, c.ClassID, err)
			continue
		}
		for _, act := range actives {
			if _, ok := seen[act.ActiveID]; ok {
				continue
			}
			detail, err := a.xxt.GetSignDetail(mobile, password, act.ActiveID)
			if err != nil {
				log.Printf("[autosign] 拉活动详情失败 active=%d: %v", act.ActiveID, err)
				continue
			}
			item := discoveredActivity{
				id:             act.ActiveID,
				name:           act.Name,
				courseID:       c.CourseID,
				classID:        c.ClassID,
				signType:       detail.SignType,
				ifRefreshEWM:   detail.IfRefreshEWM,
				nameHasSignOut: strings.Contains(act.Name, "签退"),
			}
			if info, err := a.xxt.GetSignInfo(mobile, password, act.ActiveID); err == nil {
				item.hasSignOff = info.HasSignOff()
				item.signOutID = info.SignOutID
				if info.SignOutPublishTimeStamp > 0 {
					item.signOutPublishMS = info.SignOutPublishTimeStamp
				}
			}
			seen[act.ActiveID] = item
			order = append(order, act.ActiveID)
		}
	}

	out := make([]discoveredActivity, 0, len(order))
	for _, id := range order {
		out = append(out, seen[id])
	}
	return out
}

func (a *AutoSigner) credentials(uid int64) (string, string, error) {
	var user model.User
	if err := a.db.Where("uid = ?", uid).Take(&user).Error; err != nil {
		return "", "", err
	}
	password, err := a.cc.Decrypt(user.CredentialCipher)
	if err != nil {
		return "", "", err
	}
	return user.Mobile, password, nil
}

func (a *AutoSigner) windowAt(now time.Time) *windowInfo {
	weekday := int(now.Weekday())
	if weekday == 0 {
		weekday = 7
	}
	if !containsDay(a.Days(), weekday) {
		return nil
	}
	for _, p := range a.cfg.Periods {
		start, okS := parseClock(p.Start)
		end, okE := parseClock(p.End)
		if !okS || !okE {
			continue
		}
		rs := time.Date(now.Year(), now.Month(), now.Day(), start.hour, start.minute, 0, 0, now.Location())
		re := time.Date(now.Year(), now.Month(), now.Day(), end.hour, end.minute, 0, 0, now.Location())
		if within(now, rs.Add(-time.Duration(a.cfg.StartLeadMinutes)*time.Minute), rs.Add(time.Duration(a.cfg.StartLagMinutes)*time.Minute)) {
			return &windowInfo{Name: p.Name, Phase: "start"}
		}
		if within(now, re.Add(-time.Duration(a.cfg.EndLeadMinutes)*time.Minute), re.Add(time.Duration(a.cfg.EndLagMinutes)*time.Minute)) {
			return &windowInfo{Name: p.Name, Phase: "end"}
		}
	}
	return nil
}

func (a *AutoSigner) nextWindow(now time.Time) (string, bool) {
	for day := 0; day < 8; day++ {
		base := now.AddDate(0, 0, day)
		weekday := int(base.Weekday())
		if weekday == 0 {
			weekday = 7
		}
		if !containsDay(a.Days(), weekday) {
			continue
		}
		for _, p := range a.cfg.Periods {
			start, ok := parseClock(p.Start)
			if !ok {
				continue
			}
			at := time.Date(base.Year(), base.Month(), base.Day(), start.hour, start.minute, 0, 0, now.Location())
			if at.After(now) {
				return fmt.Sprintf("%s 签到扫描 @ %s", p.Name, at.Format("01-02 15:04")), true
			}
		}
	}
	return "", false
}

type clock struct {
	hour   int
	minute int
}

func parseClock(text string) (clock, bool) {
	parts := strings.Split(strings.TrimSpace(text), ":")
	if len(parts) != 2 {
		return clock{}, false
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return clock{}, false
	}
	return clock{hour: h, minute: m}, true
}

func containsDay(days []int, weekday int) bool {
	for _, d := range days {
		if d == weekday {
			return true
		}
	}
	return false
}

func within(now, from, to time.Time) bool {
	return !now.Before(from) && !now.After(to)
}
