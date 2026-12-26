package shop

import (
	"fmt"
	"io"
)

// orderNumberAlphabet は、注文番号の8文字に使う32種です（数字と英大文字から、見間違えやすい 0・O・1・I を除いた）。
const orderNumberAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

// orderNumberLen は、接頭辞の後の文字数です。
const orderNumberLen = 8

// newOrderNumber は、接頭辞に、乱数で選んだ8文字を付けた注文番号を作ります。連番にしません（注文の数を外から推し量れないように）。
// 32種は2の5乗なので、5ビットずつ読めば偏りなく選べます（8文字で5バイト）。
// 不変条件: SHOP-INV-53
func newOrderNumber(prefix string, random io.Reader) (string, error) {
	var buf [5]byte
	if _, err := io.ReadFull(random, buf[:]); err != nil {
		return "", fmt.Errorf("order number: %w", err)
	}
	bits := uint64(buf[0])<<32 | uint64(buf[1])<<24 | uint64(buf[2])<<16 | uint64(buf[3])<<8 | uint64(buf[4])
	out := make([]byte, orderNumberLen)
	for i := orderNumberLen - 1; i >= 0; i-- {
		out[i] = orderNumberAlphabet[bits&31]
		bits >>= 5
	}
	return prefix + string(out), nil
}

// validOrderNumber は、記録に出してよい注文番号の形（接頭辞と8文字）かです（DD-9 の書かないもの）。
func validOrderNumber(prefix, n string) bool {
	if len(n) != len(prefix)+orderNumberLen || n[:len(prefix)] != prefix {
		return false
	}
	for i := len(prefix); i < len(n); i++ {
		found := false
		for j := 0; j < len(orderNumberAlphabet); j++ {
			if n[i] == orderNumberAlphabet[j] {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
