package shop

import (
	"bytes"
	"crypto/rand"
	"regexp"
	"testing"
)

// TestOrderNumber_PrefixAndAlphabet は、注文番号が接頭辞と、0・O・1・I を含まない32種の8文字で、連番にならないことを確かめます（TC-87）。
// 不変条件: SHOP-INV-53
func TestOrderNumber_PrefixAndAlphabet(t *testing.T) {
	shape := regexp.MustCompile(`^JGW-[2-9A-HJ-NP-Z]{8}$`)
	seen := map[string]bool{}
	used := map[byte]bool{}
	var prev string
	ascending := 0
	for i := 0; i < 1000; i++ {
		n, err := newOrderNumber("JGW-", rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		if !shape.MatchString(n) {
			t.Fatalf("number %q has the wrong shape", n)
		}
		if !validOrderNumber("JGW-", n) {
			t.Fatalf("validOrderNumber(%q) = false", n)
		}
		seen[n] = true
		for j := 4; j < len(n); j++ {
			used[n[j]] = true
		}
		if n > prev {
			ascending++
		}
		prev = n
	}
	if len(seen) < 999 {
		t.Errorf("only %d distinct numbers in 1000", len(seen))
	}
	if len(used) != 32 {
		t.Errorf("used %d characters, want all 32", len(used))
	}
	if ascending > 600 {
		t.Errorf("%d of 1000 numbers were larger than the one before (looks sequential)", ascending)
	}
}

// TestOrderNumber_FixedBytes は、同じ乱数なら同じ番号になり、5バイトの全部のビットを使うことを確かめます（試験で乱数を差し替える口。R-12）。
func TestOrderNumber_FixedBytes(t *testing.T) {
	zero, _ := newOrderNumber("ORD-", bytes.NewReader(make([]byte, 5)))
	ones, _ := newOrderNumber("ORD-", bytes.NewReader([]byte{0xff, 0xff, 0xff, 0xff, 0xff}))
	if zero != "ORD-22222222" || ones != "ORD-ZZZZZZZZ" {
		t.Errorf("zero = %q, ones = %q", zero, ones)
	}
	// 5ビットずつ 0〜7 と 31〜24 になる並び（5バイトの全部のビットを、上から順に使うこと）
	up, _ := newOrderNumber("ORD-", bytes.NewReader([]byte{0x00, 0x44, 0x32, 0x14, 0xc7}))
	down, _ := newOrderNumber("ORD-", bytes.NewReader([]byte{0xff, 0xbb, 0xcd, 0xeb, 0x38}))
	if up != "ORD-23456789" || down != "ORD-ZYXWVUTS" {
		t.Errorf("up = %q, down = %q", up, down)
	}
	if _, err := newOrderNumber("ORD-", bytes.NewReader([]byte{1, 2})); err == nil {
		t.Error("a short random read was accepted")
	}
	for _, bad := range []string{"ORD-2222222", "ORD-222222220", "ORD-2222222O", "XRD-22222222"} {
		if validOrderNumber("ORD-", bad) {
			t.Errorf("validOrderNumber(%q) = true", bad)
		}
	}
}
