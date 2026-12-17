// Package orderkey は表の行の並び順キーを作る。
//
// npm の fractional-indexing（3.x、BASE_62_DIGITS）の generateKeyBetween(last, null) を移植したもので、
// Web 画面が同じライブラリで作るキーと完全に一致する。
package orderkey

import (
	"errors"
	"fmt"
	"strings"
)

const (
	base62Digits = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	zeroDigit    = '0'

	// 整数部の先頭文字は桁数を表す。a-z は正の桁数（"a" が 2 桁）、A-Z は負の桁数（"Z" が 2 桁）。
	smallestPositiveHead = 'a'
	largestPositiveHead  = 'z'
	smallestNegativeHead = 'A'
	largestNegativeHead  = 'Z'
	shortestIntegerLen   = 2

	// 最小の整数は、最も長い負の桁数の先頭文字と、0 だけの数字 26 個。
	smallestIntegerZeros = 26

	// 先頭の整数部が無いときの最初のキー。
	firstKey = "a0"
)

var (
	smallestInteger = string(smallestNegativeHead) + strings.Repeat(string(zeroDigit), smallestIntegerZeros)

	// ErrInvalidKey は、並び順キーとして不正な文字列を渡されたことを表す。
	ErrInvalidKey = errors.New("不正な並び順キーです")
)

// Valid は key が並び順キーとして有効かを返す。空文字は有効なキーではない。
func Valid(key string) bool {
	return key != "" && validateKey(key) == nil
}

// After は last の後ろに並ぶキーを返す。last が空なら最初のキーを返す。
func After(last string) (string, error) {
	if last == "" {
		return firstKey, nil
	}
	if err := validateKey(last); err != nil {
		return "", err
	}
	integer, fraction := splitKey(last)
	if next, ok := incrementInteger(integer); ok {
		return next, nil
	}
	return integer + midpointToEnd(fraction), nil
}

func digitValue(c byte) int {
	return strings.IndexByte(base62Digits, c)
}

// integerLength は整数部の先頭文字から整数部の長さを求める。先頭文字が不正なら false を返す。
func integerLength(head byte) (int, bool) {
	switch {
	case head >= smallestPositiveHead && head <= largestPositiveHead:
		return int(head-smallestPositiveHead) + shortestIntegerLen, true
	case head >= smallestNegativeHead && head <= largestNegativeHead:
		return int(largestNegativeHead-head) + shortestIntegerLen, true
	}
	return 0, false
}

// validateKey は fractional-indexing の validateOrderKey と同じ条件でキーを調べる。
// あわせて、数字が base62 の文字であることも調べる。
func validateKey(key string) error {
	if key == smallestInteger {
		return fmt.Errorf("%w: %q", ErrInvalidKey, key)
	}
	for i := 0; i < len(key); i++ {
		if digitValue(key[i]) < 0 {
			return fmt.Errorf("%w: %q", ErrInvalidKey, key)
		}
	}
	length, ok := integerLength(key[0])
	if !ok || length > len(key) {
		return fmt.Errorf("%w: %q", ErrInvalidKey, key)
	}
	if key[len(key)-1] == zeroDigit && len(key) > length {
		return fmt.Errorf("%w: %q", ErrInvalidKey, key)
	}
	return nil
}

// splitKey は検証済みのキーを整数部と小数部に分ける（getIntegerPart）。
func splitKey(key string) (integer, fraction string) {
	length, _ := integerLength(key[0])
	return key[:length], key[length:]
}

// incrementInteger は整数部に 1 を足す。最大の整数なら false を返す。
func incrementInteger(integer string) (string, bool) {
	head := integer[0]
	trailing := ""
	for i := len(integer) - 1; i >= 1; i-- {
		d := digitValue(integer[i]) + 1
		if d < len(base62Digits) {
			return integer[:i] + string(base62Digits[d]) + trailing, true
		}
		trailing = string(zeroDigit) + trailing
	}
	// 数字の全桁から繰り上がる。trailing は 0 だけになっている。
	switch head {
	case largestNegativeHead:
		return string(smallestPositiveHead) + string(zeroDigit), true
	case largestPositiveHead:
		return "", false
	}
	nextHead := head + 1
	if nextHead > smallestPositiveHead {
		return string(nextHead) + trailing + string(zeroDigit), true
	}
	return string(nextHead) + trailing[1:], true
}

// midpointToEnd は小数部 fraction より大きい、上限なしの最短の小数部を返す（midpoint(fraction, null)）。
func midpointToEnd(fraction string) string {
	digitA := 0
	if fraction != "" {
		digitA = digitValue(fraction[0])
	}
	if len(base62Digits)-digitA > 1 {
		// Math.round(0.5 * (digitA + 62)) は、.5 を切り上げる整数の中央値と同じ。
		return string(base62Digits[(digitA+len(base62Digits)+1)/2])
	}
	return string(base62Digits[digitA]) + midpointToEnd(fraction[1:])
}
