package indicator

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

// T-091：ComputeFrom 用呼叫端給的 K 棒，⛔ 不讀 DB；跟 Compute 對同一份 K 棒產出相同的指標。
func TestComputeFromMatchesComputeWithoutReading(t *testing.T) {
	all := enoughCandles(150)
	readOnly := &stubIndicatorRepo{}
	viaRead := newTestEngine(&stubCandleRepo{candles: all[len(all)-lookback:]}, readOnly)
	want, err := viaRead.Compute(context.Background(), "2454", "1m")
	if err != nil {
		t.Fatal(err)
	}

	// 讀取會失敗的 repo：ComputeFrom 若讀了 DB 就會拿到錯誤。超過 lookback 根時只用最後 lookback 根。
	given := &stubIndicatorRepo{}
	e := newTestEngine(&stubCandleRepo{err: errors.New("⛔ 不該讀 DB")}, given)
	got, err := e.ComputeFrom(context.Background(), "2454", "1m", all)
	if err != nil {
		t.Fatalf("ComputeFrom ⛔ 不該讀 DB：%v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("同一份 K 棒的指標應相同\n got=%+v\nwant=%+v", got, want)
	}
	if given.upserted != 1 {
		t.Fatalf("ComputeFrom 也要落盤，upserted=%d", given.upserted)
	}
}

// 資料不足的錯誤分類⛔ 不變。
func TestComputeFromInsufficientCandles(t *testing.T) {
	e := newTestEngine(&stubCandleRepo{err: errors.New("⛔ 不該讀 DB")}, &stubIndicatorRepo{})
	_, err := e.ComputeFrom(context.Background(), "2454", "1m", enoughCandles(minCandles-1))
	if !errors.Is(err, ErrInsufficientCandles) {
		t.Fatalf("應是 ErrInsufficientCandles，得到 %v", err)
	}
}
