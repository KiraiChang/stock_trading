package store

import (
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// T-098 7.4：只在 PostgreSQL 跑的股利驗證（scripts/test-cash-ledger-pg.sh）。

// 同一筆權利的入帳與撤銷並行：只有一方成功，另一方回 DIVIDEND_NOT_PENDING，帳表跟成功的那一方一致。
func TestPostgresDividendReceiveCancelRace(t *testing.T) {
	requireStorePG(t)
	f := newLedgerFixture(t)
	f.open("1000")
	received, cancelled := 0, 0
	for i := 0; i < 8; i++ {
		d := f.mustDividend(fmt.Sprintf("R%03d", i), "2026-12-10", "2026-12-20", "10", fmt.Sprintf("d%d", i))
		var wg sync.WaitGroup
		start := make(chan struct{})
		var recvErr, cancelErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, recvErr = f.receiveDividend(d.ID, "10", taipeiAt(2026, 12, 20, 10, 0, 0), i, fmt.Sprintf("r%d", i))
		}()
		go func() {
			defer wg.Done()
			<-start
			_, cancelErr = f.cancelDividend(d.ID, "取消", fmt.Sprintf("c%d", i))
		}()
		close(start)
		wg.Wait()
		if (recvErr == nil) == (cancelErr == nil) {
			t.Fatalf("第 %d 輪要剛好一方成功：入帳 %v、撤銷 %v", i, recvErr, cancelErr)
		}
		loser := recvErr
		if loser == nil {
			loser = cancelErr
		}
		asRejected(t, loser, LedgerCodeDividendNotPending, false)
		row := f.listDividends("")[0]
		for _, r := range f.listDividends("") {
			if r.ID == d.ID {
				row = r
			}
		}
		events := f.count(fmt.Sprintf(`portfolio_cash_events WHERE dividend_id=%d`, d.ID))
		cancels := f.count(fmt.Sprintf(`portfolio_dividends WHERE cancels_dividend_id=%d`, d.ID))
		if recvErr == nil {
			received++
			if row.Status != DividendStatusReceived || events != 1 || cancels != 0 {
				t.Fatalf("入帳勝出：%+v %d %d", row, events, cancels)
			}
		} else {
			cancelled++
			if row.Status != DividendStatusCancelled || events != 0 || cancels != 1 {
				t.Fatalf("撤銷勝出：%+v %d %d", row, events, cancels)
			}
		}
	}
	if want := fmt.Sprintf("%d", 1000+10*received); f.balance() != want {
		t.Fatalf("現金要等於入帳的筆數 × 10：%s，要 %s（入帳 %d、撤銷 %d）", f.balance(), want, received, cancelled)
	}
}

// 入帳與估值並行：每次估值的「現金 ＋ 還沒入帳的應收股利（預估＝實收）」都不變，帶上界重算逐字相同。
func TestPostgresValuationStableDuringDividendReceipts(t *testing.T) {
	requireStorePG(t)
	f := newLedgerFixture(t)
	f.open("1000")
	const n = 12
	var ids []uint64
	for i := 0; i < n; i++ {
		ids = append(ids, f.mustDividend(fmt.Sprintf("V%03d", i), "2026-12-10", "2026-12-20", "10", fmt.Sprintf("d%d", i)).ID)
	}
	asOf := taipeiAt(2026, 12, 21, 9, 0, 0)
	want := mustDec(fmt.Sprintf("%d", 1000+10*n))
	reader := NewCashLedgerRepo(f.cash.(*positionRepo).db).(*positionRepo)
	reader.now = f.cash.(*positionRepo).now
	done := make(chan struct{})
	var mu sync.Mutex
	var bad []string
	var snapshots []*LedgerValuation
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-done:
				return
			default:
			}
			v, err := reader.GetLedgerValuation(f.ctx, LedgerValuationRequest{PortfolioID: f.pid, AsOf: asOf})
			if err != nil {
				mu.Lock()
				bad = append(bad, err.Error())
				mu.Unlock()
				return
			}
			total := v.Cash
			for _, d := range v.Dividends {
				if !d.Received {
					total = total.Add(d.ExpectedAmount)
				}
			}
			mu.Lock()
			if !total.Equal(want) || len(v.Dividends) != n {
				bad = append(bad, fmt.Sprintf("現金 %s ＋ 應收 → %s（%d 筆）", v.Cash, total, len(v.Dividends)))
			}
			snapshots = append(snapshots, v)
			mu.Unlock()
		}
	}()
	for i, id := range ids {
		if _, err := f.receiveDividend(id, "10", taipeiAt(2026, 12, 20, 10, 0, 0), i, fmt.Sprintf("r%d", i)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(done)
	wg.Wait()
	if len(bad) > 0 {
		t.Fatalf("並行讀取不一致：%v", bad)
	}
	if len(snapshots) < 2 {
		t.Fatalf("讀取次數太少：%d", len(snapshots))
	}
	for _, s := range []*LedgerValuation{snapshots[0], snapshots[len(snapshots)/2]} {
		again := f.valuation(asOf, &s.Bounds)
		if fmt.Sprintf("%+v", again) != fmt.Sprintf("%+v", s) {
			t.Fatalf("帶上界重算要相同：\n%+v\n%+v", again, s)
		}
	}
}

// 盤點腳本的 overdue_dividends 跟 API 的 overdue 一致（發放日用遠在過去或未來的日期，跟執行當天無關）。
func TestPostgresDividendInventoryMatchesAPI(t *testing.T) {
	requireStorePG(t)
	queries := inventoryQueries(t)
	if queries["overdue_dividends"] == "" {
		t.Fatal("盤點腳本要有 overdue_dividends")
	}
	f := newLedgerFixture(t)
	f.open("1000")
	overdue := f.mustDividend("1101", "2026-12-01", "2026-12-01", "10", "a")
	f.mustDividend("1102", "2026-12-01", "2099-12-31", "10", "b") // 還沒到發放日
	rcv := f.mustDividend("1103", "2026-12-01", "2026-12-01", "10", "c")
	if _, err := f.receiveDividend(rcv.ID, "10", taipeiAt(2026, 12, 1, 10, 0, 0), 0, "rc"); err != nil {
		t.Fatal(err)
	}
	cnl := f.mustDividend("1104", "2026-12-01", "2026-12-01", "10", "d")
	if _, err := f.cancelDividend(cnl.ID, "取消", "cd"); err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		PortfolioID uint64          `db:"portfolio_id"`
		DividendID  uint64          `db:"dividend_id"`
		Symbol      string          `db:"symbol"`
		Amount      decimal.Decimal `db:"expected_amount"`
	}
	if err := f.cash.(*positionRepo).db.Unsafe().Select(&rows, queries["overdue_dividends"]); err != nil {
		t.Fatal(err)
	}
	var api []uint64
	for _, d := range f.listDividends("") {
		if d.Overdue {
			api = append(api, d.ID)
		}
	}
	var got []uint64
	for _, r := range rows {
		got = append(got, r.DividendID)
	}
	sort.Slice(got, func(i, j int) bool { return got[i] < got[j] })
	if len(got) != 1 || got[0] != overdue.ID || len(api) != 1 || api[0] != overdue.ID || rows[0].Symbol != "1101" {
		t.Fatalf("逾期股利：腳本 %v、API %v", got, api)
	}
}
