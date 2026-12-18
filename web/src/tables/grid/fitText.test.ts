import { describe, expect, it } from "vitest";
import { fitText } from "./fitText";

const CHAR_WIDTH = 10;
const measure = (text: string): number => Array.from(text).length * CHAR_WIDTH;

describe("fitText", () => {
  it("fitText_収まる文字列_そのまま返す", () => {
    // 3 文字（30）は幅 30 に収まる
    const text = "abc";

    const fitted = fitText(text, 30, measure);

    expect(fitted).toBe("abc");
  });

  it("fitText_収まらない文字列_末尾を削って省略記号を付ける", () => {
    // 幅 30 は 3 文字分。省略記号を含めて 3 文字に収まるよう「ab…」になる
    const text = "abcdef";

    const fitted = fitText(text, 30, measure);

    expect(fitted).toBe("ab…");
  });

  it("fitText_省略記号も収まらない幅_省略記号だけ返す", () => {
    // 幅 0 では 1 文字も入らないが、先頭の 1 件は描くので省略記号を返す
    const text = "abcdef";

    const fitted = fitText(text, 0, measure);

    expect(fitted).toBe("…");
  });
});
