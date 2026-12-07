package store

import (
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// T-098 v0.8：只在 PostgreSQL 跑的並行與量級驗證。只由 scripts/test-cash-ledger-pg.sh 執行
// （拋棄式 postgres），⛔ 不指向 dev 或 live。

func requireStorePG(t *testing.T) {
	t.Helper()
	if os.Getenv("STORE_PG_DSN") == "" {
		t.Skip("STORE_PG_DSN 未設定（用 scripts/test-cash-ledger-pg.sh）")
	}
}

// 兩個連線同時用同一個冪等鍵登錄同一筆成交：兩份都成功、一份是重送，拿到同一個成交與待交割 ID。
func TestPostgresConcurrentTradeResend(t *testing.T) {
	requireStorePG(t)
	f := newLedgerFixture(t)
	f.open("0")
	const rounds = 30
	for i := 0; i < rounds; i++ {
		symbol := fmt.Sprintf("S%03d", i)
		key := fmt.Sprintf("buy-%d", i)
		// 先建好持股列（版本 1）：審查指出的路徑是第二份等在持股鎖上、拿到鎖時版本已被推進。
		if _, err := f.cash.ApplyTrade(f.ctx, f.pid, &PositionTransaction{
			Symbol: symbol, EventType: PositionEventBuy, OccurredAt: f.at(9 + i),
			Shares: nullDec("1"), Price: nullDec("10"), Fee: decimal.Zero, Tax: decimal.Zero,
		}, 0, &TradeSettlementRequest{ExpectedSettleDate: f.at(9 + i).Add(48 * time.Hour), IdempotencyKey: "seed-" + key}); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		start := make(chan struct{})
		results := make([]*TradeResult, 2)
		errs := make([]error, 2)
		for g := 0; g < 2; g++ {
			wg.Add(1)
			go func(g int) {
				defer wg.Done()
				<-start
				results[g], errs[g] = f.cash.ApplyTrade(f.ctx, f.pid, &PositionTransaction{
					Symbol: symbol, EventType: PositionEventBuy, OccurredAt: f.at(10 + i),
					Shares: nullDec("1"), Price: nullDec("10"), Fee: decimal.Zero, Tax: decimal.Zero,
				}, 1, &TradeSettlementRequest{ExpectedSettleDate: f.at(10 + i).Add(48 * time.Hour), IdempotencyKey: key})
			}(g)
		}
		close(start)
		wg.Wait()
		for g := 0; g < 2; g++ {
			if errs[g] != nil {
				t.Fatalf("第 %d 輪第 %d 份：同鍵並行重送要回原成交，得到 %v", i, g, errs[g])
			}
		}
		a, b := results[0], results[1]
		if a.Replayed == b.Replayed || a.Settlement.ID != b.Settlement.ID ||
			a.Settlement.TradeEventID != b.Settlement.TradeEventID || a.Position.Version != 2 || b.Position.Version != 2 {
			t.Fatalf("第 %d 輪：要一份寫入、一份重送，且是同一筆成交與待交割：%+v %+v", i, a, b)
		}
	}
}

// 開帳與成交並行：成交要嘛建了待交割，要嘛出現在開帳回報的缺口裡，⛔ 不會兩邊都漏掉。
func TestPostgresConcurrentOpenAndTrade(t *testing.T) {
	requireStorePG(t)
	f := newLedgerFixture(t)
	db := f.cash.(*positionRepo).db
	const rounds = 30
	withSettlement, inGaps := 0, 0
	for i := 0; i < rounds; i++ {
		pid := uint64(100 + i)
		createTestPortfolio(t, f.pos, pid)
		var wg sync.WaitGroup
		start := make(chan struct{})
		var opened *CashLedgerResult
		var traded *TradeResult
		var openErr, tradeErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			opened, openErr = f.cash.OpenCashAccount(f.ctx, OpenCashAccountRequest{
				PortfolioID: pid, Amount: mustDec("1000"), EffectiveAt: f.at(0), IdempotencyKey: "open",
			})
		}()
		go func() {
			defer wg.Done()
			<-start
			traded, tradeErr = f.cash.ApplyTrade(f.ctx, pid, &PositionTransaction{
				Symbol: "2330", EventType: PositionEventBuy, OccurredAt: f.at(5),
				Shares: nullDec("1"), Price: nullDec("10"), Fee: decimal.Zero, Tax: decimal.Zero,
			}, 0, &TradeSettlementRequest{ExpectedSettleDate: f.at(5).Add(48 * time.Hour), IdempotencyKey: "buy"})
		}()
		close(start)
		wg.Wait()
		if openErr != nil || tradeErr != nil {
			t.Fatalf("第 %d 輪：%v %v", i, openErr, tradeErr)
		}
		tradeID := traded.Position.LastEventID
		gap := len(opened.SettlementGaps) == 1 && opened.SettlementGaps[0] == tradeID
		switch {
		case traded.Settlement != nil && len(opened.SettlementGaps) == 0:
			withSettlement++
		case traded.Settlement == nil && gap:
			inGaps++
		default:
			t.Fatalf("第 %d 輪：成交 %d 的待交割 %+v、開帳缺口 %v——兩邊都漏掉或重複", i, tradeID, traded.Settlement, opened.SettlementGaps)
		}
	}
	var n int
	if err := db.Get(&n, `SELECT COUNT(*) FROM portfolio_cash_accounts`); err != nil || n != rounds {
		t.Fatalf("帳戶數 %d %v", n, err)
	}
	t.Logf("%d 輪：成交在開帳後（建待交割）%d 輪、成交在開帳前（列為缺口）%d 輪", rounds, withSettlement, inGaps)
}

// 量級：一個帳戶 5 萬筆事件時，讀現在餘額、在現在附近寫入、補登最早時點、列最近 50 筆的耗時。
// 只記錄數字（寫進計畫書），門檻放寬到 5 秒只擋退化成不可用的情況。
func TestPostgresCashLedgerScale(t *testing.T) {
	requireStorePG(t)
	f := newLedgerFixture(t)
	opened := f.open("0")
	db := f.cash.(*positionRepo).db
	const total = 50000
	accountID := opened.Account.ID
	nowMin := int(f.now.Sub(f.t0) / time.Minute)
	step := float64(nowMin-10) / total
	sum := decimal.Zero
	begin := time.Now()
	const batch = 1000
	for b := 0; b < total; b += batch {
		q := `INSERT INTO portfolio_cash_events
			(account_id,portfolio_id,currency,event_type,amount,effective_at,effective_seq,recorded_at,
			 idempotency_key,request_hash,reason,evidence) VALUES `
		args := make([]any, 0, batch*10)
		for i := b; i < b+batch; i++ {
			if i > b {
				q += ","
			}
			q += "(?,?,'TWD','DEPOSIT',?,?,0,?,?,'h','','')"
			amt := mustDec("1.5")
			sum = sum.Add(amt)
			at := f.t0.Add(time.Duration(float64(time.Minute) * step * float64(i+1)))
			args = append(args, accountID, f.pid, amt, at, at, fmt.Sprintf("bulk-%d", i))
		}
		if _, err := db.Exec(db.Rebind(q), args...); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(db.Rebind(`UPDATE portfolio_cash_accounts SET projected_balance=?, version=version+1 WHERE id=?`), sum, accountID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ANALYZE portfolio_cash_events`); err != nil {
		t.Fatal(err)
	}
	t.Logf("灌入 %d 筆：%v", total, time.Since(begin))

	measure := func(name string, fn func() error) time.Duration {
		t.Helper()
		start := time.Now()
		if err := fn(); err != nil {
			t.Fatalf("%s：%v", name, err)
		}
		d := time.Since(start)
		t.Logf("%s：%v", name, d)
		if d > 5*time.Second {
			t.Fatalf("%s 超過 5 秒：%v", name, d)
		}
		return d
	}
	measure("讀現在餘額", func() error {
		a, err := f.cash.GetCashAccount(f.ctx, f.pid, "TWD")
		if err == nil && !a.Balance.Equal(sum) {
			err = fmt.Errorf("餘額 %s ≠ %s", a.Balance, sum)
		}
		return err
	})
	measure("在現在寫入一筆出金", func() error {
		_, err := f.cashEvent(CashEventWithdrawal, "1", nowMin, 0, "w-now")
		return err
	})
	measure("在現在之後寫入一筆未來入金", func() error {
		_, err := f.cashEvent(CashEventDeposit, "1", nowMin+60, 0, "d-future")
		return err
	})
	measure("補登最早時點（重放全部 5 萬筆）", func() error {
		_, err := f.cashEvent(CashEventDeposit, "1", 1, 0, "d-early")
		return err
	})
	measure("列最近 50 筆", func() error {
		rows, err := f.cash.ListCashEvents(f.ctx, f.pid, "TWD", 50)
		if err == nil && len(rows) != 50 {
			err = fmt.Errorf("筆數 %d", len(rows))
		}
		return err
	})
	var plan []string
	if err := db.Select(&plan, db.Rebind(`EXPLAIN SELECT `+cashEventColumns+`
		FROM portfolio_cash_events WHERE account_id=? AND effective_at > ?`), accountID, f.now); err != nil {
		t.Fatal(err)
	}
	t.Logf("未來事件查詢的計畫：%v", plan)
}

// 7.1 複審 P2 的並行版：一邊持續寫入明天才生效的入金，一邊讀餘額（GetCashAccount 與已交割重送兩條路）。
// 未來入金⛔ 不影響現在的餘額，所以每一次讀到的都必須剛好是 900；兩個快照混用時會讀到負數或其他值。
func TestPostgresBalanceReadDuringFutureWrites(t *testing.T) {
	requireStorePG(t)
	f := newLedgerFixture(t)
	f.open("1000")
	res, err := f.trade(PositionEventBuy, "1", "100", "0", "0", 10, 0, "b1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.confirm(res.Settlement, 20, 0, "s1"); err != nil {
		t.Fatal(err)
	}
	nowMin := int(f.now.Sub(f.t0) / time.Minute)
	const writes = 200
	stop := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	reads, bad := 0, []string{}
	record := func(path, got string) {
		mu.Lock()
		defer mu.Unlock()
		reads++
		if got != "900" && len(bad) < 10 {
			bad = append(bad, path+"="+got)
		}
	}
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if g%2 == 0 {
					a, err := f.cash.GetCashAccount(f.ctx, f.pid, "TWD")
					if err != nil {
						t.Error(err)
						return
					}
					record("GetCashAccount", a.Balance.String())
				} else {
					r, err := f.confirm(res.Settlement, 20, 0, "s1")
					if err != nil || !r.Replayed {
						t.Errorf("已交割重送：%+v %v", r, err)
						return
					}
					record("ConfirmSettlement 重送", r.Account.Balance.String())
				}
			}
		}(g)
	}
	for i := 0; i < writes; i++ {
		if _, err := f.cashEvent(CashEventDeposit, "300", nowMin+24*60+i, 0, fmt.Sprintf("d-%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	wg.Wait()
	t.Logf("寫入 %d 筆未來入金期間讀了 %d 次餘額", writes, reads)
	if len(bad) > 0 {
		t.Fatalf("讀到的現在餘額要一直是 900，得到：%v", bad)
	}
	if b := f.balance(); b != "900" {
		t.Fatalf("最後餘額 %s", b)
	}
}

// 7.1 複審 P2 的確定性版本：帳戶列讀完的那一刻，用正式的 RecordCashEvent 提交一筆明天生效的入金 300。
// 單一語句的讀取在這之前就已取得快照，讀到的是寫入前的一致資料；若拆回兩個語句（先投影、再未來事件），
// 這筆入金會被扣掉、卻還沒加進投影：100 − 300 = −200。只在 PostgreSQL 跑：SQLite 是單一連線，
// 讀取的交易還沒結束時寫不進去。
func TestPostgresBalanceIgnoresEventCommittedAfterAccountRead(t *testing.T) {
	requireStorePG(t)
	f := newLedgerFixture(t)
	f.open("100")
	nowMin := int(f.now.Sub(f.t0) / time.Minute)
	repo := f.cash.(*positionRepo)
	fired := false
	repo.afterAccountRead = func() {
		if fired {
			return
		}
		fired = true
		if _, err := f.cashEvent(CashEventDeposit, "300", nowMin+24*60, 0, "d-tomorrow"); err != nil {
			t.Fatal(err)
		}
	}
	got, err := f.cash.GetCashAccount(f.ctx, f.pid, "TWD")
	repo.afterAccountRead = nil
	if err != nil {
		t.Fatal(err)
	}
	if !fired || got.Balance.String() != "100" || got.ProjectedBalance.String() != "100" || got.ScheduledCount != 0 {
		t.Fatalf("讀到的要是寫入前的一致資料（餘額 100、投影 100、預定 0）：%+v", got)
	}
	after, err := f.cash.GetCashAccount(f.ctx, f.pid, "TWD")
	if err != nil {
		t.Fatal(err)
	}
	if after.Balance.String() != "100" || after.ProjectedBalance.String() != "400" || after.ScheduledCount != 1 {
		t.Fatalf("寫入後：餘額仍是 100、投影 400、預定 1：%+v", after)
	}
}
