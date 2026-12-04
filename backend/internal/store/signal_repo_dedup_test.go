package store

import (
	"context"
	"testing"
	"time"
)

// I-142：A 規則 DB 判重的時間窗查詢。PostgreSQL 的同一組案例在 internal/database 的
// TestPostgresMigrations…SignalListForDedup。
func TestSignalRepoListForDedup(t *testing.T) {
	ctx := context.Background()
	repo := NewSignalRepo(backtestRepoTestDB(t))
	base := time.Date(2031, 2, 3, 1, 15, 0, 0, time.UTC) // 台北 09:15
	tpe := time.FixedZone("TPE", 8*3600)
	ins := func(sym, typ, dir string, ts time.Time) Signal {
		t.Helper()
		s := Signal{Symbol: sym, SignalType: typ, Direction: dir, Price: 100, Volume: 1000, Support: 95, Timestamp: ts, CreatedAt: ts}
		if err := repo.Insert(ctx, &s); err != nil {
			t.Fatalf("insert: %v", err)
		}
		return s
	}
	ids := func(rows []Signal) map[uint64]bool {
		m := map[uint64]bool{}
		for _, r := range rows {
			m[r.ID] = true
		}
		return m
	}

	edge := ins("2330", "SUPPORT_BOUNCE", "WATCH", base.Add(-15*time.Minute)) // 剛好 15 分鐘前：⛔ 不在窗口（from 是開區間）
	in1 := ins("2330", "SUPPORT_BOUNCE", "WATCH", base.Add(-14*time.Minute))
	same := ins("2330", "SUPPORT_BOUNCE", "WATCH", base)           // 同一根 K 棒：在窗口（to 是閉區間）
	ins("2330", "SUPPORT_BOUNCE", "WATCH", base.Add(time.Minute))  // 比候選新：⛔ 不在窗口
	ins("2330", "BREAKDOWN", "SELL", base.Add(-time.Minute))       // 別的類型
	ins("2330", "SUPPORT_BOUNCE", "BUY", base.Add(-time.Minute))   // 別的方向
	ins("2454", "SUPPORT_BOUNCE", "WATCH", base.Add(-time.Minute)) // 別檔
	// ⛔ 沒有筆數上限：窗口內再多 30 筆同類型。
	for i := 0; i < 30; i++ {
		ins("2330", "SUPPORT_BOUNCE", "WATCH", base.Add(-10*time.Minute+time.Duration(i)*time.Second))
	}

	rows, err := repo.ListForDedup(ctx, "2330", "SUPPORT_BOUNCE", "WATCH", base.Add(-15*time.Minute), base)
	if err != nil {
		t.Fatal(err)
	}
	got := ids(rows)
	if len(rows) != 32 || !got[in1.ID] || !got[same.ID] || got[edge.ID] {
		t.Fatalf("窗口（15 分鐘前, 候選］內的 32 筆，⛔ 不含剛好 15 分鐘前與比候選新的：%d 筆 %v", len(rows), got)
	}
	for i := 1; i < len(rows); i++ {
		if rows[i].Timestamp.After(rows[i-1].Timestamp) {
			t.Fatal("要依 ts 由新到舊")
		}
	}

	// 時區混用（review P2-4）：舊列的 ts 以 UTC 寫入，候選用同一時刻的 +08:00 查——要查得到。
	// SQLite 把時間存成帶時區的文字，SQL 字串比較會漏掉它；時間範圍由 Go 依實際時刻判斷。
	old := ins("1101", "BREAKOUT", "BUY", base.Add(-5*time.Minute))
	cand := base.In(tpe)
	rows, err = repo.ListForDedup(ctx, "1101", "BREAKOUT", "BUY", cand.Add(-15*time.Minute), cand)
	if err != nil || len(rows) != 1 || rows[0].ID != old.ID {
		t.Fatalf("同一時刻、不同時區表示的候選要查得到 UTC 的舊列：%+v %v", rows, err)
	}
	// 反過來：舊列以 +08:00 寫入、候選用 UTC。
	old2 := ins("1102", "BREAKOUT", "BUY", base.Add(-5*time.Minute).In(tpe))
	rows, err = repo.ListForDedup(ctx, "1102", "BREAKOUT", "BUY", base.Add(-15*time.Minute), base)
	if err != nil || len(rows) != 1 || rows[0].ID != old2.ID {
		t.Fatalf("+08:00 寫入的舊列，用 UTC 的候選也要查得到：%+v %v", rows, err)
	}
}
