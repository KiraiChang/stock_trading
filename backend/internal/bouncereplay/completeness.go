package bouncereplay

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/trading/backend/internal/store"
	"github.com/trading/backend/pkg/timeutil"
)

// ── 分母的完整性（T-091 計畫書 3.5）──────────────────────────────────
//
// 覆蓋率的分母是「live 實際評估的筆數」。存證漏寫的評估會從分母消失、把覆蓋率灌高；整輪漏寫時 job_runs 與 intraday_rounds
// 還會互相對得上。所以依預定交易日逐一核對每一個排定槽位，缺口要有獨立的證據（log）證明受影響的標的與送出時間的上界：
//
//   - 缺件只影響受影響標的（B 照 3.4 記成起點，或維持不確定到窗口結束），分母用最壞情況（缺口的標的都當成「有評估、⛔ 不可對帳」）；
//   - 標的範圍不明或證據矛盾（槽位對應不到或重複、同一輪 started／finished 的實例不同、同一個實例的持鎖區間交疊）才擋整個窗口。

// RoundRec 是一輪在 DB 的紀錄（intraday_rounds 加上同一個 run_id 的 job_runs 與逐檔列）。
type RoundRec struct {
	RunID            uint64
	Source           string
	ScheduledAt      time.Time
	LockAt           store.NullTime
	FinishedAt       store.NullTime
	Outcome          string
	EvidenceFailures int
	JobStatus        string // ""＝沒有 job_runs
	SymbolsTotal     int
	Rows             []RowRec
}

// RowRec 是逐檔列的完整性欄位。
type RowRec struct {
	Symbol     string
	DataStatus string
	HasEval    bool
}

// OrphanJob 是有 job_runs、卻⛔ 沒有 intraday_rounds 的盤中輪次（例如寫輪次紀錄失敗、休市日的 skipped）。
type OrphanJob struct {
	RunID     uint64
	Status    string
	Error     string
	StartedAt time.Time
}

// 交接 log 裡用得到的訊息（scheduler 的 intraday.go／intraday_refill.go／scheduler.go）。
const (
	logStarted       = "intraday round started"
	logFinished      = "intraday round finished"
	logSymbols       = "intraday round symbols"
	logRunNotCreated = "intraday evidence unavailable: run not created"
	logLockSkipped   = "intraday round skipped: lock wait timeout"
	logInstance      = "scheduler instance started"
	logEvidenceFail  = "intraday evidence write failed"
)

// LogEvent 是交接 log 的一則（zap 的 JSON；時間是毫秒精度）。
type LogEvent struct {
	Msg         string
	TS          time.Time
	RunID       uint64
	Source      string
	ScheduledAt time.Time
	Instance    string
	Symbols     []string
	HasSymbols  bool
	Symbol      string // 存證寫入失敗的那一則（""＝輪次層級的寫入）
}

// zapTimeLayout 是 logging 套件的 ISO8601TimeEncoder。
const zapTimeLayout = "2006-01-02T15:04:05.000Z0700"

// logPrecision：log 的時間截到毫秒，當上界用時要加回去（⛔ 不能比真正的時刻早）。
const logPrecision = time.Millisecond

// ParseLogs 讀交接的 log（一行一則 JSON；⛔ 不是 JSON 的行略過）。只留完整性檢查用得到的訊息。
func ParseLogs(r io.Reader) ([]LogEvent, error) {
	want := map[string]bool{logStarted: true, logFinished: true, logSymbols: true, logRunNotCreated: true, logLockSkipped: true, logInstance: true, logEvidenceFail: true}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var out []LogEvent
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			continue // 截斷或混進其他輸出的行；需要的訊息若因此缺掉，會在完整性檢查裡現形
		}
		msg, _ := m["msg"].(string)
		if !want[msg] {
			continue
		}
		ev := LogEvent{Msg: msg}
		ts, _ := m["ts"].(string)
		t, err := time.Parse(zapTimeLayout, ts)
		if err != nil {
			return nil, fmt.Errorf("log 第 %d 行的 ts 格式不對：%q", n, ts)
		}
		ev.TS = t
		if v, ok := m["run_id"].(float64); ok {
			ev.RunID = uint64(v)
		}
		ev.Source, _ = m["source"].(string)
		ev.Instance, _ = m["scheduler_instance"].(string)
		ev.Symbol, _ = m["symbol"].(string)
		if s, ok := m["scheduled_at"].(string); ok {
			if t, err := time.Parse(zapTimeLayout, s); err == nil {
				ev.ScheduledAt = t
			}
		}
		if v, ok := m["symbols"].([]any); ok {
			ev.HasSymbols = true
			for _, x := range v {
				if s, ok := x.(string); ok {
					ev.Symbols = append(ev.Symbols, s)
				}
			}
		}
		if ev.Source == "" && (msg == logRunNotCreated || msg == logLockSkipped || msg == logSymbols) {
			ev.Source = store.IntradaySourceScheduled // 這三則只在盤中排程的輪次記
		}
		out = append(out, ev)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].TS.Before(out[j].TS) })
	return out, nil
}

// Gap 是一個缺口：live 可能評估過、重播卻⛔ 沒有那一筆（或那幾筆）的紀錄。
type Gap struct {
	Day      string
	Slot     time.Time
	Kind     string
	Symbols  []string
	Bound    time.Time // 那一輪可能送出時間的可證明上界（Forever 時無意義）
	BoundBy  string
	Forever  bool // ⛔ 沒有可驗證的上界：受影響標的的 B 維持不確定到窗口結束
	Evidence []string
	// Extra：最壞情況要加進分母的筆數＝受影響標的裡、⛔ 沒有載入成評估的（缺列或評估段沒寫）。
	// 列在而且評估過、只因存證寫入失敗被列為受影響的標的已經在分母裡，⛔ 不重複加。
	Extra int
}

// Completeness 是 3.5 的檢查結果。
type Completeness struct {
	Gaps  []Gap
	Fatal []string       // 擋整個窗口的原因（標的範圍不明、證據矛盾）
	Notes []string       // ⛔ 不影響分母的觀察（例如逐檔列完整、但輪次收尾寫失敗）
	Extra map[string]int // 每日最壞情況要加進分母的筆數
}

// OK：⛔ 沒有擋整個窗口的原因。
func (c *Completeness) OK() bool { return c != nil && len(c.Fatal) == 0 }

const (
	slotStep     = 5 * time.Minute
	slotTolerant = 60 * time.Second
)

// ExpectedSlots 是一個預定交易日的 55 個槽位（09:00～13:30 每 5 分鐘，台北時間）。
func ExpectedSlots(d string) ([]time.Time, error) { return FixedRoundTimes(d) }

// slotOf 把 scheduled_at 對應到槽位：台北時間往下取整到 5 分鐘，差距要小於 60 秒。
func slotOf(t time.Time) (time.Time, bool) {
	l := t.In(timeutil.TaipeiTZ)
	s := time.Date(l.Year(), l.Month(), l.Day(), l.Hour(), l.Minute()-l.Minute()%5, 0, 0, timeutil.TaipeiTZ)
	return s, t.Sub(s) >= 0 && t.Sub(s) < slotTolerant
}

// logKey 是一輪在 log 裡的身分：有 run_id 就用它；run_id 0（建不了 job_runs）用來源、實例與排定時刻。
func logKey(runID uint64, source, instance string, scheduledAt time.Time) string {
	if runID != 0 {
		return fmt.Sprintf("id:%d", runID)
	}
	return fmt.Sprintf("0:%s:%s:%d", source, instance, scheduledAt.UnixMilli())
}

type roundLogs struct {
	key                        string
	source, instance           string
	scheduledAt                time.Time
	started, finished, symbols *LogEvent
	runNotCreated, lockSkipped *LogEvent
}

// CheckCompleteness 依預定交易日逐一核對槽位（3.5），找出缺口、受影響標的與送出時間的上界（3.4 的上界規則）。
func CheckCompleteness(expected []string, rounds []RoundRec, orphans []OrphanJob, logs []LogEvent) *Completeness {
	c := &Completeness{Extra: map[string]int{}}
	if len(expected) == 0 {
		c.Fatal = append(c.Fatal, "沒有預定交易日清單")
		return c
	}
	expDay := map[string]bool{}
	for _, d := range expected {
		expDay[d] = true
	}

	// log 依輪次分組。run_id 0 的輪次：started、symbols、finished 帶同一個排定時刻與實例；run not created 只有排定時刻。
	byKey := map[string]*roundLogs{}
	var order []*roundLogs
	get := func(ev *LogEvent) *roundLogs {
		k := logKey(ev.RunID, ev.Source, ev.Instance, ev.ScheduledAt)
		rl := byKey[k]
		if rl == nil {
			rl = &roundLogs{key: k, source: ev.Source, instance: ev.Instance, scheduledAt: ev.ScheduledAt}
			byKey[k] = rl
			order = append(order, rl)
		}
		return rl
	}
	var notCreated []*LogEvent
	evFail := map[uint64][]string{} // run_id → 存證寫入失敗的標的（"" 是輪次層級）
	for i := range logs {
		ev := &logs[i]
		switch ev.Msg {
		case logInstance:
			// 實例換了（backend 重啟）：列出時刻；3.4 的上界⛔ 不跨實例。
			c.Notes = append(c.Notes, fmt.Sprintf("scheduler 實例 %s 啟動於 %s", ev.Instance, ev.TS.In(timeutil.TaipeiTZ).Format(time.RFC3339)))
			continue
		case logRunNotCreated:
			notCreated = append(notCreated, ev)
			continue
		case logEvidenceFail:
			evFail[ev.RunID] = append(evFail[ev.RunID], ev.Symbol)
			continue
		}
		rl := get(ev)
		switch ev.Msg {
		case logStarted:
			if rl.started == nil {
				rl.started = ev
			}
		case logFinished:
			if rl.finished == nil {
				rl.finished = ev
			}
		case logSymbols:
			if rl.symbols == nil {
				rl.symbols = ev
			}
		case logLockSkipped:
			rl.lockSkipped = ev
		}
	}
	// 證據矛盾：同一輪的 started 與 finished 都在、實例卻不同。
	for _, rl := range order {
		if rl.started != nil && rl.finished != nil && rl.started.Instance != rl.finished.Instance {
			c.Fatal = append(c.Fatal, fmt.Sprintf("同一輪（%s）的 started／finished 實例不同：%s／%s", rl.key, rl.started.Instance, rl.finished.Instance))
		}
		if rl.started != nil && rl.symbols != nil && rl.started.Instance != rl.symbols.Instance {
			c.Fatal = append(c.Fatal, fmt.Sprintf("同一輪（%s）的 started／symbols 實例不同", rl.key))
		}
	}
	c.checkOverlaps(order, rounds)

	// 每一個排定的盤中輪次對到一個槽位。
	type view struct {
		db     *RoundRec
		orphan *OrphanJob
		logs   *roundLogs
		at     time.Time
	}
	slots := map[int64][]view{}
	place := func(v view) {
		s, ok := slotOf(v.at)
		if !ok {
			c.Fatal = append(c.Fatal, fmt.Sprintf("排定時刻 %s 對應不到槽位（差距 ≥ 60 秒）", v.at.In(timeutil.TaipeiTZ).Format(time.RFC3339Nano)))
			return
		}
		d := day(s)
		if !expDay[d] {
			c.Fatal = append(c.Fatal, fmt.Sprintf("預定交易日清單之外的 %s 出現盤中輪次（%s）", d, s.In(timeutil.TaipeiTZ).Format("15:04")))
			return
		}
		slots[s.UnixNano()] = append(slots[s.UnixNano()], v)
	}
	dbIDs := map[uint64]bool{}
	for i := range rounds {
		r := &rounds[i]
		dbIDs[r.RunID] = true
		if r.Source != store.IntradaySourceScheduled {
			continue
		}
		place(view{db: r, logs: byKey[logKey(r.RunID, "", "", time.Time{})], at: r.ScheduledAt})
	}
	for i := range orphans {
		o := &orphans[i]
		dbIDs[o.RunID] = true
		if strings.Contains(o.Error, "market_closed") {
			if d := day(o.StartedAt); expDay[d] {
				c.Fatal = append(c.Fatal, fmt.Sprintf("預定交易日 %s 出現 market_closed（確認休市的日子要從清單扣除）", d))
			}
			continue
		}
		rl := byKey[logKey(o.RunID, "", "", time.Time{})]
		switch {
		case rl != nil && rl.started != nil:
			place(view{orphan: o, logs: rl, at: rl.started.ScheduledAt})
		case rl != nil && rl.lockSkipped != nil:
			place(view{orphan: o, logs: rl, at: rl.lockSkipped.ScheduledAt})
		case rl != nil && rl.symbols != nil && !rl.symbols.ScheduledAt.IsZero():
			// 缺 started（log 遺失）：symbols 帶同一輪的排定時刻，槽位與受影響標的都確定得了（上界照 3.4：有 finished 用它，沒有就不確定到窗口結束）。
			place(view{orphan: o, logs: rl, at: rl.symbols.ScheduledAt})
		case rl != nil && rl.finished != nil && !rl.finished.ScheduledAt.IsZero():
			place(view{orphan: o, logs: rl, at: rl.finished.ScheduledAt}) // 只用來定位；⛔ 沒有 symbols 時 roundGap 仍會擋整窗
		default:
			if expDay[day(o.StartedAt)] {
				c.Fatal = append(c.Fatal, fmt.Sprintf("job_runs %d（%s）⛔ 沒有 intraday_rounds，也找不到它的 log（槽位確定不了）", o.RunID, o.Status))
			}
		}
	}
	// 只在 log 裡的盤中輪次（建不了 job_runs 的 run_id 0、或 DB 整個沒有那一輪）。
	for _, rl := range order {
		if rl.source != store.IntradaySourceScheduled {
			continue
		}
		var id uint64
		if rl.started != nil {
			id = rl.started.RunID
		} else if rl.symbols != nil {
			id = rl.symbols.RunID
		} else if rl.lockSkipped != nil {
			id = rl.lockSkipped.RunID
		}
		if id != 0 && dbIDs[id] {
			continue
		}
		if rl.started == nil && rl.symbols == nil && rl.lockSkipped == nil {
			continue // 只有 finished：會在它的 started 那一側處理；兩者都沒有就沒有可對應的槽位
		}
		place(view{logs: rl, at: rl.scheduledAt})
	}

	want := map[int64]bool{}
	for _, d := range expected {
		ts, err := ExpectedSlots(d)
		if err != nil {
			c.Fatal = append(c.Fatal, err.Error())
			continue
		}
		for _, s := range ts {
			want[s.UnixNano()] = true
		}
	}
	for k, vs := range slots {
		if !want[k] {
			c.Fatal = append(c.Fatal, fmt.Sprintf("多出來的盤中輪次：%s ⛔ 不是預期槽位（%d 輪）", time.Unix(0, k).In(timeutil.TaipeiTZ).Format("2006-01-02 15:04"), len(vs)))
		}
	}
	for _, d := range expected {
		ts, _ := ExpectedSlots(d)
		for _, s := range ts {
			vs := slots[s.UnixNano()]
			label := s.In(timeutil.TaipeiTZ).Format("2006-01-02 15:04")
			if len(vs) > 1 {
				c.Fatal = append(c.Fatal, fmt.Sprintf("槽位 %s 對到 %d 輪", label, len(vs)))
				continue
			}
			var v view
			if len(vs) == 1 {
				v = vs[0]
			}
			g, fatal := roundGap(s, label, v.db, v.orphan, v.logs, notCreated, evFail)
			if fatal != "" {
				c.Fatal = append(c.Fatal, fatal)
				continue
			}
			if v.db != nil && v.db.EvidenceFailures > 0 && g == nil {
				c.Notes = append(c.Notes, fmt.Sprintf("槽位 %s（run %d）evidence_failures=%d，只有輪次層級的寫入失敗、逐檔列與評估段完整（⛔ 不影響分母）", label, v.db.RunID, v.db.EvidenceFailures))
			}
			if g == nil {
				continue
			}
			c.bound(g, v.db, v.logs, logs)
			c.Gaps = append(c.Gaps, *g)
			c.Extra[g.Day] += g.Extra
		}
	}
	sort.Strings(c.Fatal)
	return c
}

// jobFinished 是 job_runs 正常收尾的狀態；其他（running、aborted、空值、未列名的新狀態）一律當成中斷。
var jobFinished = map[string]bool{"success": true, "partial": true, "failed": true, "skipped": true}

// roundGap 判斷一個槽位的那一輪有沒有缺口；有缺口但受影響標的確定不了時回 fatal。
func roundGap(slot time.Time, label string, db *RoundRec, orphan *OrphanJob, rl *roundLogs, notCreated []*LogEvent, evFail map[uint64][]string) (*Gap, string) {
	g := &Gap{Day: day(slot), Slot: slot}
	logSyms := func() ([]string, bool) {
		if rl == nil || rl.symbols == nil {
			return nil, false
		}
		g.Evidence = append(g.Evidence, fmt.Sprintf("%s（%d 檔）", logSymbols, len(rl.symbols.Symbols)))
		return rl.symbols.Symbols, true
	}
	switch {
	case db == nil && orphan != nil && (orphan.Status == "skipped" || strings.Contains(orphan.Error, "watchlist_fetch")):
		return nil, "" // 等鎖逾時或讀不到自選清單：⛔ 沒有評估
	case db == nil && rl != nil && rl.lockSkipped != nil && rl.started == nil:
		return nil, ""
	case db == nil:
		g.Kind = "整輪缺漏"
		syms, ok := logSyms()
		if !ok {
			ev := "⛔ 沒有任何紀錄"
			for _, nc := range notCreated {
				if s, ok := slotOf(nc.ScheduledAt); ok && s.Equal(slot) {
					ev = "只有 run not created"
				}
			}
			return nil, fmt.Sprintf("槽位 %s 整輪缺漏，而且⛔ 沒有 %s（受影響標的不明；%s）", label, logSymbols, ev)
		}
		g.Symbols = append([]string(nil), syms...)
		g.Extra = len(g.Symbols)
	case db.Outcome != store.IntradayOutcomeExecuted:
		return nil, "" // skipped_lock_timeout、failed：⛔ 沒有評估
	default:
		have := map[string]bool{}
		settled := map[string]bool{}
		var noEval []string
		for _, row := range db.Rows {
			have[row.Symbol] = true
			if row.HasEval || row.DataStatus != "written" {
				settled[row.Symbol] = true
			} else {
				noEval = append(noEval, row.Symbol)
			}
		}
		affected := map[string]bool{}
		var kinds []string
		switch {
		case !jobFinished[db.JobStatus]:
			// 中斷：running、重啟後被改成 aborted（symbols_total 仍是 0）、⛔ 沒有 job_runs，以及未列名的狀態——⛔ 不預設為完整。
			kinds = append(kinds, "中斷")
			syms, ok := logSyms()
			if !ok {
				return nil, fmt.Sprintf("槽位 %s（run %d）中斷，而且⛔ 沒有 %s（受影響標的不明）", label, db.RunID, logSymbols)
			}
			for _, s := range syms {
				if !settled[s] {
					affected[s] = true
				}
			}
		case len(db.Rows) < db.SymbolsTotal:
			kinds = append(kinds, "逐檔列不足")
			syms, ok := logSyms()
			if !ok {
				return nil, fmt.Sprintf("槽位 %s（run %d）逐檔列 %d／%d，而且⛔ 沒有 %s（受影響標的不明）", label, db.RunID, len(db.Rows), db.SymbolsTotal, logSymbols)
			}
			missing := 0
			for _, s := range syms {
				if !have[s] {
					affected[s] = true
					missing++
				}
			}
			if missing != db.SymbolsTotal-len(db.Rows) || len(syms) != db.SymbolsTotal {
				return nil, fmt.Sprintf("槽位 %s（run %d）%s 的標的跟缺的筆數對不上（log %d 檔、缺 %d、symbols_total %d）",
					label, db.RunID, logSymbols, len(syms), db.SymbolsTotal-len(db.Rows), db.SymbolsTotal)
			}
		}
		if len(noEval) > 0 {
			kinds = append(kinds, "評估段沒寫")
			for _, s := range noEval {
				affected[s] = true
			}
		}
		g.Extra = len(affected)
		if db.EvidenceFailures > 0 {
			// 存證寫入失敗：受影響標的只認那一輪 intraday evidence write failed 的 log（逐檔列在、評估過的那幾檔也算受影響，
			// 讓 B 從它起算；⛔ 不重複加進分母）。找不到那一輪的失敗 log：受影響標的範圍不明。
			fs, ok := evFail[db.RunID]
			if !ok {
				return nil, fmt.Sprintf("槽位 %s（run %d）evidence_failures=%d，而且⛔ 沒有 %s（受影響標的不明）", label, db.RunID, db.EvidenceFailures, logEvidenceFail)
			}
			n := 0
			for _, s := range fs {
				if s != "" && !affected[s] {
					affected[s] = true
					n++
				}
			}
			if n > 0 {
				kinds = append(kinds, "存證寫入失敗")
				g.Evidence = append(g.Evidence, fmt.Sprintf("%s（%d 檔）", logEvidenceFail, n))
			}
		}
		if len(affected) == 0 {
			return nil, ""
		}
		g.Kind = strings.Join(kinds, "、")
		for s := range affected {
			g.Symbols = append(g.Symbols, s)
		}
	}
	sort.Strings(g.Symbols)
	if len(g.Symbols) == 0 {
		return nil, ""
	}
	return g, ""
}

// bound 依序取 3.4 的上界：① 那一輪自己的完成紀錄（finished log；評估段沒寫的單檔可用 exec_finished_at）；
// ② 它的 started（S、實例 I）之後，同一個實例、另一輪的持鎖紀錄（started 或 finished）時刻大於 S 的最早一筆；
// ③ 都沒有：⛔ 沒有可驗證的上界，維持不確定到窗口結束。log 的時刻截到毫秒，當上界時加 1 毫秒。
func (c *Completeness) bound(g *Gap, db *RoundRec, rl *roundLogs, logs []LogEvent) {
	switch {
	case rl != nil && rl.finished != nil:
		g.Bound, g.BoundBy = rl.finished.TS.Add(logPrecision), logFinished
		return
	case db != nil && db.FinishedAt.Valid:
		g.Bound, g.BoundBy = db.FinishedAt.Time, "exec_finished_at"
		return
	case rl == nil || rl.started == nil:
		g.Forever, g.BoundBy = true, "⛔ 沒有 started 也沒有 finished"
		return
	}
	s := rl.started
	for i := range logs {
		ev := &logs[i]
		if (ev.Msg != logStarted && ev.Msg != logFinished) || ev.Instance != s.Instance || !ev.TS.After(s.TS) {
			continue
		}
		if logKey(ev.RunID, ev.Source, ev.Instance, ev.ScheduledAt) == rl.key {
			continue
		}
		g.Bound = ev.TS.Add(logPrecision)
		g.BoundBy = fmt.Sprintf("同一個實例的下一筆持鎖紀錄（%s run %d %s）", ev.Source, ev.RunID, ev.Msg)
		return
	}
	g.Forever, g.BoundBy = true, "同一個實例之後⛔ 沒有持鎖紀錄"
}

// checkOverlaps：同一個實例的持鎖區間（started～finished 的 log）、以及 DB 的 lock_acquired_at～exec_finished_at 互不交疊。
// 交疊表示鎖失效，3.4 的上界規則⛔ 不成立。
func (c *Completeness) checkOverlaps(order []*roundLogs, rounds []RoundRec) {
	type iv struct {
		from, to time.Time
		what     string
	}
	check := func(scope string, ivs []iv) {
		sort.Slice(ivs, func(i, j int) bool { return ivs[i].from.Before(ivs[j].from) })
		for i := 1; i < len(ivs); i++ {
			if ivs[i].from.Before(ivs[i-1].to) {
				c.Fatal = append(c.Fatal, fmt.Sprintf("%s的持鎖區間交疊：%s 與 %s", scope, ivs[i-1].what, ivs[i].what))
			}
		}
	}
	byInst := map[string][]iv{}
	for _, rl := range order {
		if rl.started != nil && rl.finished != nil && rl.started.Instance == rl.finished.Instance {
			byInst[rl.started.Instance] = append(byInst[rl.started.Instance], iv{rl.started.TS, rl.finished.TS, rl.key})
		}
	}
	for inst, ivs := range byInst {
		check("實例 "+inst+" ", ivs)
	}
	var db []iv
	for _, r := range rounds {
		if r.LockAt.Valid && r.FinishedAt.Valid {
			db = append(db, iv{r.LockAt.Time, r.FinishedAt.Time, fmt.Sprintf("run %d（%s）", r.RunID, r.Source)})
		}
	}
	check("DB ", db)
}
