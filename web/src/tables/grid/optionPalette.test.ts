import { describe, expect, it } from "vitest";
import type { Column } from "../../api/types";
import { labelColors, OPTION_PALETTE } from "./optionPalette";

const [GRAY, BROWN, , , GREEN, , , , RED] = OPTION_PALETTE;

function selectColumn(options: Column["options"]): Column {
  return { id: "c1", name: "状態", type: "select", options };
}

describe("labelColors", () => {
  it("labelColors_選択肢にパレットの色名がある_その色を返す", () => {
    // 一覧の先頭（位置では gray）でも、color が green ならそれが優先される
    const column = selectColumn([{ label: "完了", color: "green" }]);

    const colors = labelColors(column, "完了");

    expect(colors).toBe(GREEN);
  });

  it("labelColors_色名がbrown_brownの色を返す", () => {
    // バックエンドの色名 brown は、位置（先頭なら gray）ではなく色名で解決される
    const column = selectColumn([{ label: "a", color: "brown" }]);

    const colors = labelColors(column, "a");

    expect(colors).toBe(BROWN);
  });

  it("labelColors_色名がパレットに無い_一覧での位置で決める", () => {
    // 2 番目の選択肢の color は未知の名前。位置 1 のパレットの色（OPTION_PALETTE[1]）になる
    const column = selectColumn([
      { label: "a", color: "gray" },
      { label: "b", color: "unknown" },
    ]);

    const colors = labelColors(column, "b");

    expect(colors).toBe(OPTION_PALETTE[1]);
  });

  it("labelColors_位置がパレットの数を超える_先頭から循環する", () => {
    // パレットの数を超えた位置は、一周して先頭の gray になる
    const options = Array.from({ length: OPTION_PALETTE.length + 1 }, (_, i) => ({ label: `o${i}`, color: "unknown" }));
    const column = selectColumn(options);

    const colors = labelColors(column, `o${OPTION_PALETTE.length}`);

    expect(colors).toBe(GRAY);
  });

  it("labelColors_最後のパレット位置_末尾の色を返す", () => {
    // 最後の位置は red
    const options = Array.from({ length: OPTION_PALETTE.length }, (_, i) => ({ label: `o${i}`, color: "unknown" }));
    const column = selectColumn(options);

    const colors = labelColors(column, `o${OPTION_PALETTE.length - 1}`);

    expect(colors).toBe(RED);
  });

  it("labelColors_一覧に無い値_grayを返す", () => {
    // 選択肢が削除された後に残った値
    const column = selectColumn([{ label: "a", color: "blue" }]);

    const colors = labelColors(column, "消えた値");

    expect(colors).toBe(GRAY);
  });
});
