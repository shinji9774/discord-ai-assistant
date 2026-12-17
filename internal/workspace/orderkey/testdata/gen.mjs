// orderkey.After の期待値 (after_cases.json) を npm の fractional-indexing(3.x) で生成する。
//
// 再生成手順（リポジトリに node_modules を作らない）:
//   1. スクラッチの作業ディレクトリで次を実行する。
//        npm init -y && npm install fractional-indexing@3
//   2. そのディレクトリをカレントにして、次を実行する。
//        node <repo>/internal/workspace/orderkey/testdata/gen.mjs > <repo>/internal/workspace/orderkey/testdata/after_cases.json
//
// パッケージの解決: gen.mjs はリポジトリ内にあり、リポジトリ側から node_modules は見えない。
// そのため createRequire でカレントディレクトリを起点にパッケージを解決し、動的 import する。
import { createRequire } from "node:module";
import { pathToFileURL } from "node:url";
import assert from "node:assert/strict";

const requireFromCwd = createRequire(process.cwd() + "/");
const entry = requireFromCwd.resolve("fractional-indexing");
const { generateKeyBetween } = await import(pathToFileURL(entry).href);

const CHAIN_LENGTH = 200;
const MIDDLE_KEY_COUNT = 30;
// 整数部の桁数が変わる境目と、整数部が最大のキー（"z" + "z"×26）
const LARGEST_INTEGER = "z" + "z".repeat(26);
// 整数部が最大のキーに小数部を付けたもの。小数部の中間値の計算（再帰を含む）を通す。
const LARGEST_INTEGER_FRACTIONS = ["V", "z", "zz", "zV", "1", "A", "zzz"];
const BOUNDARY_KEYS = [
  "az", "Zz", "b09", "bzz", "czzz", "Zy", "Yzz", "a0", LARGEST_INTEGER,
  ...LARGEST_INTEGER_FRACTIONS.map((f) => LARGEST_INTEGER + f),
];
// ライブラリが validateOrderKey でエラーにする入力（Go 側の不正キーテストの根拠）
const INVALID_KEYS = ["0", "a", "b0", "a10", "A" + "0".repeat(26)];

// null から末尾に足し続けた列
const chain = [];
let key = generateKeyBetween(null, null);
for (let i = 0; i < CHAIN_LENGTH; i++) {
  chain.push(key);
  key = generateKeyBetween(key, null);
}

// 2 つのキーの間を二分し続けて作る、小数部を持つ中間のキー
const middleKeys = [];
let lower = "a0";
let upper = "a1";
for (let i = 0; i < MIDDLE_KEY_COUNT; i++) {
  const mid = generateKeyBetween(lower, upper);
  middleKeys.push(mid);
  if (i % 2 === 0) lower = mid;
  else upper = mid;
}

for (const invalid of INVALID_KEYS) {
  assert.throws(() => generateKeyBetween(invalid, null), `${invalid} はエラーになるはず`);
}

const lasts = [...new Set(["", ...chain, ...middleKeys, ...BOUNDARY_KEYS])];
const cases = lasts.map((last) => ({
  last,
  expected: generateKeyBetween(last || null, null),
}));
console.log(JSON.stringify(cases, null, 2));
