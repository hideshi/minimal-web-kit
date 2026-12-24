package lineartime

import (
	"strings"
	"testing"
	"time"
)

// series は、呼ぶたびに次の時間を返します。最後の値は繰り返します。
func series(ds ...time.Duration) func() time.Duration {
	i := -1
	return func() time.Duration {
		i = min(i+1, len(ds)-1)
		return ds[i]
	}
}

// TestLinear は、一時的な負荷では落ちず、二乗の時間は測り直しても落ちることを、決まった時間の並びで確かめる。
func TestLinear(t *testing.T) {
	const ms = time.Millisecond
	for name, c := range map[string]struct {
		long, short func() time.Duration
		want        bool
	}{
		"linear":                      {series(100 * ms), series(100 * ms), true},
		"slow machine":                {series(9000 * ms), series(9000 * ms), true},
		"load on long, then quiet":    {series(900*ms, 700*ms, 110*ms), series(100 * ms), true},
		"quadratic":                   {series(800 * ms), series(100 * ms), false},
		"quadratic on a fast machine": {series(8 * ms), series(1 * ms), false},
		"quadratic, load on short":    {series(800 * ms), series(200*ms, 100*ms), false},
	} {
		if ratio, ok := linear(c.long, c.short); ok != c.want {
			t.Errorf("%s: ok = %v (ratio %.1f), want %v", name, ok, ratio, c.want)
		}
	}
}

// TestLinear_Rounds は、不合格の前に測り直す回数を確かめる。遅い処理は、最少の回数の後に合計の時間で打ち切る。
func TestLinear_Rounds(t *testing.T) {
	for _, c := range []struct {
		long time.Duration
		want int
	}{{8 * time.Millisecond, maxRounds}, {80 * time.Second, minRounds}} {
		rounds := 0
		_, ok := linear(func() time.Duration { rounds++; return c.long }, series(c.long/parts))
		if ok || rounds != c.want {
			t.Errorf("%v: ok = %v, rounds = %d, want %d", c.long, ok, rounds, c.want)
		}
	}
}

// TestLinear_RealWork は、実際に走らせた比例の処理は通り、二乗の処理は落ちることを確かめる。
func TestLinear_RealWork(t *testing.T) {
	const n = 4096
	count := func(outer, inner int) (sum int) {
		for i := range outer {
			for j := range inner {
				sum += i ^ j
			}
		}
		return sum
	}
	sink := 0
	timed := func(times int, f func() int) func() time.Duration {
		return func() time.Duration {
			start := time.Now()
			for range times {
				sink += f()
			}
			return time.Since(start)
		}
	}
	if ratio, ok := linear(
		timed(1, func() int { return count(n, n) }),
		timed(parts, func() int { return count(n/parts, n) }),
	); !ok {
		t.Errorf("linear work: ratio %.1f", ratio)
	}
	if ratio, ok := linear(
		timed(1, func() int { return count(n, n) }),
		timed(parts, func() int { return count(n/parts, n/parts) }),
	); ok {
		t.Errorf("quadratic work passed: ratio %.1f", ratio)
	}
	_ = sink
}

// TestCheck_Inputs は、長い入力と 1/8 の入力を run に渡し、短い処理でも終わることを確かめる。
func TestCheck_Inputs(t *testing.T) {
	seen := map[int]bool{}
	Check(t, "inputs", 800, func(n int) string { return strings.Repeat("a", n) }, func(in string) {
		seen[len(in)] = true
		time.Sleep(time.Duration(len(in)) * time.Microsecond)
	})
	if len(seen) != 2 || !seen[800] || !seen[100] {
		t.Errorf("lengths: %v", seen)
	}
}
