package store

import (
	"bufio"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// T-098 7.3：只在 PostgreSQL 跑的估值驗證（scripts/test-cash-ledger-pg.sh，拋棄式 postgres）。

// navOfFacts：用帳務事實算淨值（價格固定時；store 的測試⛔ 不能 import portfolio）。
func navOfFacts(t *testing.T, v *LedgerValuation) decimal.Decimal {
	t.Helper()
	nav := v.Cash
	for _, h := range v.Holdings {
		if h.Candle == nil {
			t.Fatalf("%s 沒有價格", h.Symbol)
		}
		nav = nav.Add(h.Shares.Mul(h.Candle.Close))
	}
	for _, s := range v.Settlements {
		if s.Direction == SettlementReceive {
			nav = nav.Add(s.Amount)
		} else {
			nav = nav.Sub(s.Amount)
		}
	}
	return nav
}

// 上界讀完之後才提交的入金（生效時間早於 T）⛔ 不會混進這次的結果；下一次估值才看得到。
func TestPostgresValuationIgnoresCommitAfterBounds(t *testing.T) {
	requireStorePG(t)
	f := newLedgerFixture(t)
	f.open("100")
	reader := NewCashLedgerRepo(f.cash.(*positionRepo).db).(*positionRepo)
	reader.now = f.cash.(*positionRepo).now
	reader.hooks.afterValuationBounds = func() {
		reader.hooks.afterValuationBounds = nil
		if _, err := f.cashEvent(CashEventDeposit, "300", 5, 0, "late"); err != nil {
			t.Error(err)
		}
	}
	asOf := f.at(60)
	got, err := reader.GetLedgerValuation(f.ctx, LedgerValuationRequest{PortfolioID: f.pid, AsOf: asOf})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Cash.Equal(mustDec("100")) {
		t.Fatalf("上界之後提交的入金⛔ 不能算進來，現金 %s", got.Cash)
	}
	next := f.valuation(asOf, nil)
	if !next.Cash.Equal(mustDec("400")) || next.Bounds.CashEventID <= got.Bounds.CashEventID {
		t.Fatalf("下一次估值要看得到：%+v", next)
	}
	if again := f.valuation(asOf, &got.Bounds); !reflect.DeepEqual(again, got) {
		t.Fatalf("帶第一次的上界要重現：\n%+v\n%+v", again, got)
	}
}

// 價格固定、費用 0：一邊連續成交並確認交割，一邊反覆讀估值，淨值必須一直等於期初；
// 抽樣的結果在寫入結束後帶上界重算要逐字相同。
func TestPostgresValuationStableDuringSettlements(t *testing.T) {
	requireStorePG(t)
	f := newLedgerFixture(t)
	f.open("1000000")
	// 估值切點是 f.now（t0 之後 30 天），日 K 放在切點之前
	f.candle("2330", f.now.Add(-24*time.Hour), "10")
	asOf := f.now
	const rounds = 60
	var stop atomic.Bool
	var reads atomic.Int64
	var mu sync.Mutex
	var samples []*LedgerValuation
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; !stop.Load(); i++ {
				v, err := f.cash.GetLedgerValuation(f.ctx, LedgerValuationRequest{PortfolioID: f.pid, AsOf: asOf})
				if err != nil {
					errs <- err
					return
				}
				reads.Add(1)
				nav := v.Cash
				for _, h := range v.Holdings {
					nav = nav.Add(h.Shares.Mul(h.Candle.Close))
				}
				for _, s := range v.Settlements {
					if s.Direction == SettlementReceive {
						nav = nav.Add(s.Amount)
					} else {
						nav = nav.Sub(s.Amount)
					}
				}
				if !nav.Equal(mustDec("1000000")) || len(v.SettlementGaps) != 0 {
					errs <- fmt.Errorf("淨值 %s（現金 %s、%d 檔、%d 筆待交割、%d 個缺口）", nav, v.Cash,
						len(v.Holdings), len(v.Settlements), len(v.SettlementGaps))
					return
				}
				if i%7 == g {
					mu.Lock()
					samples = append(samples, v)
					mu.Unlock()
				}
			}
		}(g)
	}
	version := int64(0)
	for i := 0; i < rounds; i++ {
		side, key := PositionEventBuy, fmt.Sprintf("b-%d", i)
		if i%3 == 2 {
			side, key = PositionEventSell, fmt.Sprintf("s-%d", i)
		}
		res, err := f.trade(side, "1", "10", "0", "0", 10+i, version, key)
		if err != nil {
			t.Fatal(err)
		}
		version = res.Position.Version
		if _, err := f.confirm(res.Settlement, 10+i, 0, "c-"+key); err != nil {
			t.Fatal(err)
		}
	}
	stop.Store(true)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if reads.Load() < 20 {
		t.Fatalf("讀取次數太少（%d），並行沒有發生", reads.Load())
	}
	for _, s := range samples {
		if again := f.valuation(asOf, &s.Bounds); !reflect.DeepEqual(again, s) {
			t.Fatalf("帶上界重算要逐字相同：\n%+v\n%+v", again, s)
		}
	}
	final := f.valuation(asOf, nil)
	if !navOfFacts(t, final).Equal(mustDec("1000000")) || len(final.Settlements) != 0 {
		t.Fatalf("結束後：%+v", final)
	}
	t.Logf("讀了 %d 次估值、抽 %d 筆帶上界重算", reads.Load(), len(samples))
}

// inventoryQueries 讀 scripts/t098-ledger-inventory.sql 裡以「-- @query 名稱」開頭的查詢。
func inventoryQueries(t *testing.T) map[string]string {
	t.Helper()
	path := os.Getenv("T098_INVENTORY_SQL")
	if path == "" {
		t.Skip("T098_INVENTORY_SQL 未設定（用 scripts/test-cash-ledger-pg.sh）")
	}
	fh, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	out := map[string]string{}
	name := ""
	var buf strings.Builder
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "-- @query ") {
			name = strings.TrimSpace(strings.TrimPrefix(line, "-- @query "))
			buf.Reset()
			continue
		}
		if name == "" {
			continue
		}
		buf.WriteString(line + "\n")
		if strings.HasSuffix(strings.TrimSpace(line), ";") {
			out[name] = strings.TrimSuffix(strings.TrimSpace(buf.String()), ";")
			name = ""
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if out["settlement_gaps"] == "" || out["cancelled_trades"] == "" {
		t.Fatalf("盤點腳本要有 settlement_gaps 與 cancelled_trades 兩個查詢：%v", out)
	}
	return out
}

// 盤點腳本（唯讀 SQL）跟 API 的缺口清單、撤銷關係互相核對。
func TestPostgresInventoryScriptMatchesAPI(t *testing.T) {
	requireStorePG(t)
	queries := inventoryQueries(t)
	f := newLedgerFixture(t)
	f.open("10000")
	db := f.cash.(*positionRepo).db
	// 舊版寫入：切點之後、缺待交割列的 BUY 兩筆，其中一筆之後被撤銷（補一列已撤銷的對應列）
	ins := func(min int, price string) uint64 {
		tx, err := db.Beginx()
		if err != nil {
			t.Fatal(err)
		}
		id, err := insertReturningID(f.ctx, tx, "pgx", `INSERT INTO position_transactions(portfolio_id,symbol,event_type,occurred_at,shares,price,fee,tax,note)
			VALUES(?, '2330', 'BUY', ?, 3, ?, 1, 0, '')`, f.pid, f.at(min), mustDec(price))
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		return id
	}
	gapA, gapB := ins(5, "10.5"), ins(6, "11")
	// 一般成交後撤銷
	b, err := f.trade(PositionEventBuy, "1", "10", "0", "0", 7, 0, "b1")
	if err != nil {
		t.Fatal(err)
	}
	pr := f.cash.(*positionRepo)
	tx, _ := pr.db.Beginx()
	next, err := pr.replayPosition(f.ctx, tx, f.pid, "2330")
	if err != nil {
		t.Fatal(err)
	}
	cur, _ := f.pos.Get(f.ctx, f.pid, "2330")
	next.Version, next.LastEventID = cur.Version+1, cur.LastEventID
	if err := pr.upsertPosition(f.ctx, tx, &next, true, cur.Version); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.cash.CancelTrade(f.ctx, CancelTradeRequest{PortfolioID: f.pid, TradeEventID: gapB, Reason: "舊版錯登",
		IdempotencyKey: "cancel-gap", OperationCreatedAt: f.now}); err != nil {
		t.Fatal(err)
	}
	s, _ := f.cash.GetSettlement(f.ctx, f.pid, b.Settlement.ID)
	if _, err := f.cash.CancelTrade(f.ctx, CancelTradeRequest{PortfolioID: f.pid, TradeEventID: b.Event.ID, Reason: "錯登",
		ExpectedSettlementVersion: s.Version, IdempotencyKey: "cancel-b1", OperationCreatedAt: f.now}); err != nil {
		t.Fatal(err)
	}

	// 缺口：腳本 vs API（/settlements/gaps 用的 ListSettlementGaps）vs 估值
	var gaps []struct {
		PortfolioID  uint64          `db:"portfolio_id"`
		TradeEventID uint64          `db:"trade_event_id"`
		EventType    string          `db:"event_type"`
		Amount       decimal.Decimal `db:"amount"`
	}
	if err := db.Unsafe().Select(&gaps, queries["settlement_gaps"]); err != nil {
		t.Fatal(err)
	}
	api, err := f.cash.ListSettlementGaps(f.ctx, f.pid)
	if err != nil {
		t.Fatal(err)
	}
	val := f.valuation(f.now, nil)
	if len(gaps) != 1 || gaps[0].TradeEventID != gapA || gaps[0].PortfolioID != f.pid || !gaps[0].Amount.Equal(mustDec("32.5")) ||
		len(api) != 1 || api[0].ID != gapA || !api[0].Amount.Equal(gaps[0].Amount) ||
		len(val.SettlementGaps) != 1 || val.SettlementGaps[0].ID != gapA {
		t.Fatalf("缺口三方要一致（只剩 %d，金額 3 × 10.5 + 1 = 32.5）：腳本 %+v、API %+v、估值 %+v", gapA, gaps, api, val.SettlementGaps)
	}
	// 撤銷關係：腳本列出兩筆（舊版錯登與一般撤銷），跟持股事件帳一致
	var cancelled []struct {
		PortfolioID   uint64 `db:"portfolio_id"`
		Symbol        string `db:"symbol"`
		TradeEventID  uint64 `db:"trade_event_id"`
		CancelEventID uint64 `db:"cancel_event_id"`
	}
	if err := db.Unsafe().Select(&cancelled, queries["cancelled_trades"]); err != nil {
		t.Fatal(err)
	}
	var want []uint64
	txs, _ := f.pos.ListTransactions(f.ctx, f.pid, "2330", 100)
	for _, tr := range txs {
		if tr.CancelledByEventID.Valid {
			want = append(want, tr.ID)
		}
	}
	var got []uint64
	for _, c := range cancelled {
		if c.PortfolioID != f.pid || c.Symbol != "2330" || c.CancelEventID == 0 {
			t.Fatalf("撤銷關係：%+v", c)
		}
		got = append(got, c.TradeEventID)
	}
	sort.Slice(want, func(i, j int) bool { return want[i] < want[j] })
	sort.Slice(got, func(i, j int) bool { return got[i] < got[j] })
	if !reflect.DeepEqual(got, want) || len(got) != 2 {
		t.Fatalf("撤銷關係要跟事件帳一致：腳本 %v、事件帳 %v", got, want)
	}
}

// 7.3 實作審查 P3：讀完持股事件上界、還沒讀待交割上界時，提交「撤銷缺口成交」（同時新增 TRADE_CANCELLED 與一列 CANCELLED
// 的待交割）。三個上界來自同一個快照時，結果仍是撤銷前的狀態（缺口、⛔ 沒有應付）；分三個語句各取快照就會組出從來沒存在過的
// 狀態（那筆成交變成 PENDING 應付）。
func TestPostgresValuationBoundsShareOneSnapshot(t *testing.T) {
	requireStorePG(t)
	f := newLedgerFixture(t)
	f.open("10000")
	gap := f.rawBuy("2330", 10, "10", "11")
	f.syncProjection("2330")
	reader := NewCashLedgerRepo(f.cash.(*positionRepo).db).(*positionRepo)
	reader.now = f.cash.(*positionRepo).now
	reader.hooks.afterValuationBoundRead = func(table string) {
		if table != "position_transactions" {
			return
		}
		reader.hooks.afterValuationBoundRead = nil
		if _, err := f.cash.CancelTrade(f.ctx, CancelTradeRequest{PortfolioID: f.pid, TradeEventID: gap, Reason: "舊版錯登",
			IdempotencyKey: "cancel-gap", OperationCreatedAt: f.now}); err != nil {
			t.Error(err)
		}
	}
	got, err := reader.GetLedgerValuation(f.ctx, LedgerValuationRequest{PortfolioID: f.pid, AsOf: f.at(60)})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.SettlementGaps) != 1 || got.SettlementGaps[0].ID != gap || len(got.Settlements) != 0 || len(got.Holdings) != 1 {
		t.Fatalf("要是撤銷前的狀態（缺口、⛔ 沒有應付、持股 10）：gaps %+v settlements %+v holdings %+v",
			got.SettlementGaps, got.Settlements, got.Holdings)
	}
	after := f.valuation(f.at(60), nil)
	if len(after.SettlementGaps) != 0 || len(after.Settlements) != 0 || len(after.Holdings) != 0 {
		t.Fatalf("撤銷之後：%+v", after)
	}
	if again := f.valuation(f.at(60), &got.Bounds); !reflect.DeepEqual(again, got) {
		t.Fatalf("帶第一次的上界要重現：\n%+v\n%+v", again, got)
	}
}
