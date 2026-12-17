package workspace

import "discord-ai-assistant/internal/workspace/orderkey"

// reasonInvalidOrder は、並び順のキーが正しくないときの利用者向けの理由。
const reasonInvalidOrder = "並び順の値が正しくありません"

// checkOrder は order が有効な並び順キーかを調べる。空文字も不正とする。
func checkOrder(order string) error {
	if !orderkey.Valid(order) {
		return invalid(reasonInvalidOrder)
	}
	return nil
}

// checkOptionalOrder は、空文字を「指定なし（末尾に置く）」として通し、それ以外は checkOrder で調べる。
func checkOptionalOrder(order string) error {
	if order == "" {
		return nil
	}
	return checkOrder(order)
}
