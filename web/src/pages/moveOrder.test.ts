import { describe, expect, it } from "vitest";
import { orderAfterMove } from "./moveOrder";

const KEY_A = "a0";
const KEY_B = "a1";
const KEY_C = "a2";
const ORDERS = [KEY_A, KEY_B, KEY_C];
const FIRST = 0;
const MIDDLE = 1;
const LAST = 2;

describe("orderAfterMove", () => {
  it("orderAfterMove は先頭へ動かすとき、先頭の order より前のキーを返す", () => {
    // 条件: 3 件の末尾を先頭へ動かす
    // 内容: 新しいキーは、残りの先頭 a0 より小さい
    const result = orderAfterMove(ORDERS, LAST, FIRST);

    expect(result < KEY_A).toBe(true);
  });

  it("orderAfterMove は末尾へ動かすとき、残りの末尾より後ろのキーを返す", () => {
    // 条件: 3 件の先頭を末尾へ動かす
    // 内容: 新しいキーは、残りの末尾 a2 より大きい
    const result = orderAfterMove(ORDERS, FIRST, LAST);

    expect(result > KEY_C).toBe(true);
  });

  it("orderAfterMove は中間へ動かすとき、前後のキーの間のキーを返す", () => {
    // 条件: 3 件の先頭を、残りの a1 と a2 の間へ動かす
    // 内容: 新しいキーは a1 より大きく a2 より小さい
    const result = orderAfterMove(ORDERS, FIRST, MIDDLE);

    expect([result > KEY_B, result < KEY_C]).toEqual([true, true]);
  });
});
