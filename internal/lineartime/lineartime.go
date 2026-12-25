// Package lineartime は、処理の時間が入力の長さに比例することを確かめる、テスト用の部品です。
//
// 実時間の上限（「1秒以内」等）は、race検出や、並べて走るほかのテストの負荷で超えることがあるため使いません。
// 長い入力を1回処理する時間と、長さが1/8の入力を8回処理する時間を比べます。処理する量が同じなので、
// 時間が長さに比例すれば比はおよそ1、二乗ならおよそ8になり、計算機の速さや race の有無に左右されません。
// 一様に遅くなる変化（どの長さでも3倍等）は見つけません。それはベンチマークで見ます。
package lineartime

import (
	"testing"
	"time"
)

const (
	parts     = 8                    // 短い入力の長さは 1/parts で、parts 回処理する
	maxRatio  = 3.0                  // 比例（1）と二乗（8）のほぼ中間（相乗平均）
	maxRounds = 10                   // 一時的な負荷で比が崩れたときに測り直す回数の上限
	minRounds = 3                    // 不合格にする前に、少なくとも測る回数
	budget    = 20 * time.Second     // minRounds 回測った後、計測の合計がこれを超えたら測り直さない
	minSample = 5 * time.Millisecond // 1回の計測の最短の時間。短い処理は、超えるまで繰り返す
)

// Check は、build(n) の長さの入力を run で処理する時間が、長さに比例することを確かめます。
// build(k) は、長さがおよそ k に比例する入力を返します。入力を作る時間は計りません。n は 8 以上にします。
// 比は、合格でも記録します（go test -v で出る）。
func Check(t *testing.T, name string, n int, build func(n int) string, run func(in string)) {
	t.Helper()
	if n < parts {
		t.Fatalf("%s: n = %d, want %d or more", name, n, parts)
	}
	long, short := build(n), build(n/parts)
	measure := func(in string, times int) time.Duration {
		start := time.Now()
		for range times {
			run(in)
		}
		return time.Since(start)
	}
	reps := 1
	for measure(long, reps) < minSample {
		reps *= 2
	}
	ratio, ok := linear(
		func() time.Duration { return measure(long, reps) },
		func() time.Duration { return measure(short, reps*parts) },
	)
	t.Logf("%s: ratio %.2f", name, ratio)
	if !ok {
		t.Errorf("%s: time is not proportional to the input length: ratio %.1f, want %.1f or less (linear is about 1, quadratic about %d)", name, ratio, maxRatio, parts)
	}
}

// linear は、それまでの最短の時間どうしの比が maxRatio 以下になれば、そこで止めて合格にします。
// 負荷は時間を延ばすだけなので、最短の時間が本来の時間に最も近い。
func linear(long, short func() time.Duration) (ratio float64, ok bool) {
	var minLong, minShort, total time.Duration
	for i := range maxRounds {
		if i >= minRounds && total > budget {
			break
		}
		l, s := long(), short()
		total += l + s
		if i == 0 || l < minLong {
			minLong = l
		}
		if i == 0 || s < minShort {
			minShort = s
		}
		ratio = float64(minLong) / float64(max(minShort, 1))
		if ratio <= maxRatio {
			return ratio, true
		}
	}
	return ratio, false
}
