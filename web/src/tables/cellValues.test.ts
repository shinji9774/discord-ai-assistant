import { describe, expect, it } from "vitest";
import type { CellValue, Column, ColumnType, SelectOption } from "../api/types";
import cellValueCases from "../../../testdata/workspace/cell_value_cases.json";
import { asText, normalizeValue, parseTsv, toTsv } from "./cellValues";

interface CellValueCase {
  name: string;
  column: { type: ColumnType; options: SelectOption[] };
  input: unknown;
  expected: CellValue;
  addedOptions: string[];
  invalid: boolean;
}

// JSON は列の型を string と推論するため、期待値ファイルの形（Go の dto と同じ）として型を付ける
const CASES = cellValueCases as unknown as CellValueCase[];

function columnOf(spec: CellValueCase["column"]): Column {
  return { id: "c", name: "c", type: spec.type, options: spec.options };
}

function textColumn(): Column {
  return { id: "c", name: "c", type: "text", options: [] };
}

function columnOfType(type: ColumnType): Column {
  return { id: "c", name: "c", type, options: [] };
}

describe("normalizeValue", () => {
  it.each(CASES.map((c) => [c.name, c] as const))("normalizeValue は共通の期待値と一致する: %s", (_name, c) => {
    // 条件: Go と共通の期待値ファイルの 1 ケース（列の型・入力・期待する正規化結果）
    // 内容: 不正なら ok=false、そうでなければ正規化した値と追加された選択肢が一致する
    const column = columnOf(c.column);
    const expected = c.invalid
      ? { ok: false, message: expect.any(String) }
      : { ok: true, value: c.expected, addedOptions: c.addedOptions };

    const result = normalizeValue(column, c.input);

    expect(result).toEqual(expected);
  });

  it("normalizeValue は text の文字数をコードポイントで数える", () => {
    // 条件: サロゲートペアの文字（UTF-16 では 2 単位）を MAX_TEXT_LENGTH 個並べた text
    // 内容: コードポイント数は上限ちょうどなので受け付ける
    const input = "𠮷".repeat(10000);

    const result = normalizeValue(textColumn(), input);

    expect(result).toEqual({ ok: true, value: input, addedOptions: [] });
  });

  it("normalizeValue は text が上限を超えたとき、上限を桁区切りで示す理由を返す", () => {
    // 条件: 10001 文字の text
    // 内容: Go と同じ「10,000 文字まで」の案内になる
    const input = "あ".repeat(10001);

    const result = normalizeValue(textColumn(), input);

    expect(result).toEqual({ ok: false, message: "テキストは 10,000 文字までです" });
  });

  it("normalizeValue は undefined を空の値として扱う", () => {
    // 条件: 入力が undefined
    // 内容: null に正規化される
    const input = undefined;

    const result = normalizeValue(columnOfType("date"), input);

    expect(result).toEqual({ ok: true, value: null, addedOptions: [] });
  });
});

describe("asText", () => {
  it.each<[string, Column, CellValue, string | null]>([
    ["空の値は空文字列", columnOfType("text"), null, ""],
    ["multiSelect はラベルを区切って並べる", columnOfType("multiSelect"), ["a", "b"], "a, b"],
    ["person は名前を区切って並べる", columnOfType("person"), [{ id: "1", name: "太郎" }, { id: "2", name: "花子" }], "太郎, 花子"],
    ["型変更で残った値は null", columnOfType("date"), "来週", null],
  ])("asText は表示用の文字列を返す: %s", (_name, column, value, expected) => {
    // 条件: 列の型と値の組
    // 内容: 表示・検索用の文字列を返し、正規化できない値は null
    const input = { column, value };

    const result = asText(input.column, input.value);

    expect(result).toBe(expected);
  });
});

describe("parseTsv", () => {
  it("parseTsv は引用符内の改行とタブを 1 つのセルとして読む", () => {
    // 条件: 引用符で囲まれたセルに改行とタブが含まれ、引用符は "" でエスケープされる
    // 内容: 行とセルの区切りとして扱わず、1 つのセルの文字列になる
    const text = 'a\t"b\nc\td"\t"e""f"\r\ng\th\ti\n';

    const result = parseTsv(text);

    expect(result).toEqual([
      ["a", "b\nc\td", 'e"f'],
      ["g", "h", "i"],
    ]);
  });
});

describe("toTsv", () => {
  it("toTsv は改行・タブ・引用符を含むセルだけを引用符で囲む", () => {
    // 条件: 通常のセルと、改行・タブ・引用符を含むセルが混ざる
    // 内容: 特殊文字を含むセルだけが囲まれ、引用符は "" になる
    const cells = [["a", "b\nc", "d\te", 'f"g']];

    const result = toTsv(cells);

    expect(result).toBe('a\t"b\nc"\t"d\te"\t"f""g"');
  });

  it("toTsv と parseTsv を往復すると元の値に戻る", () => {
    // 条件: 空セル・改行・タブ・引用符・複数行を含むセル
    // 内容: toTsv の結果を parseTsv で読むと元のセルに戻る
    const cells = [
      ["", "b\nc", "d\te", 'f"g'],
      ["日本語", '"', "\n", ""],
    ];

    const result = parseTsv(toTsv(cells));

    expect(result).toEqual(cells);
  });
});
