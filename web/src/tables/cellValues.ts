import { MAX_TEXT_LENGTH } from "../limits";
import type { CellValue, Column, Person } from "../api/types";

// Go の internal/workspace/values.go と同じ規則。共通の期待値ファイルが正。
export type NormalizeResult =
  | { ok: true; value: CellValue; addedOptions: string[] }
  | { ok: false; message: string };

const TEXT_LIST_SEPARATOR = ", ";
const THOUSANDS_LOCALE = "en-US";
const ISO_DATE = /^(\d{4})-(\d{2})-(\d{2})$/;
const SLASH_DATE = /^(\d{4})\/(\d{1,2})\/(\d{1,2})$/;
const LINK_SCHEMES = ["http://", "https://"];
const TSV_CELL_SEPARATOR = "\t";
const TSV_QUOTE = '"';

const REASON_NOT_STRING = "文字列で入力してください";
const REASON_NOT_LABELS = "ラベルの配列で入力してください";
const REASON_NOT_PEOPLE = "参加者の配列で入力してください";
const REASON_PERSON_ID = "参加者の ID が必要です";
const REASON_DATE = "日付は YYYY-MM-DD か YYYY/M/D の形式で入力してください";
const REASON_LINK = "リンクは http:// か https:// で始まる URL にしてください";

function accepted(value: CellValue, addedOptions: string[] = []): NormalizeResult {
  return { ok: true, value, addedOptions };
}

function rejected(message: string): NormalizeResult {
  return { ok: false, message };
}

function isEmptyInput(input: unknown): boolean {
  return input === null || input === undefined;
}

export function normalizeValue(col: Column, input: unknown): NormalizeResult {
  if (isEmptyInput(input)) return accepted(null);
  switch (col.type) {
    case "text":
      return normalizeText(input);
    case "select":
      return normalizeSelect(col, input);
    case "multiSelect":
      return normalizeMultiSelect(col, input);
    case "date":
      return normalizeDate(input);
    case "person":
      return normalizePerson(input);
    case "link":
      return normalizeLink(input);
  }
}

// 表示・検索・並べ替え用の文字列。正規化できない値（型変更の残り）は null。
export function asText(col: Column, v: CellValue): string | null {
  const result = normalizeValue(col, v);
  if (!result.ok) return null;
  const { value } = result;
  if (value === null) return "";
  if (typeof value === "string") return value;
  return elementTexts(value).join(TEXT_LIST_SEPARATOR);
}

// multiSelect のラベル、person の名前
export function elementTexts(value: string[] | Person[]): string[] {
  return value.map((e) => (typeof e === "string" ? e : e.name));
}

function withThousandsSeparator(n: number): string {
  return n.toLocaleString(THOUSANDS_LOCALE);
}

function countCodePoints(s: string): number {
  return Array.from(s).length;
}

function normalizeText(input: unknown): NormalizeResult {
  if (typeof input !== "string") return rejected(REASON_NOT_STRING);
  if (input === "") return accepted(null);
  if (countCodePoints(input) > MAX_TEXT_LENGTH) {
    return rejected(`テキストは ${withThousandsSeparator(MAX_TEXT_LENGTH)} 文字までです`);
  }
  return accepted(input);
}

function normalizeSelect(col: Column, input: unknown): NormalizeResult {
  if (typeof input !== "string") return rejected(REASON_NOT_STRING);
  if (input === "") return accepted(null);
  return accepted(input, missingLabels(col, [input]));
}

function normalizeMultiSelect(col: Column, input: unknown): NormalizeResult {
  if (!Array.isArray(input)) return rejected(REASON_NOT_LABELS);
  const labels: unknown[] = input;
  if (!labels.every((l) => l === null || typeof l === "string")) return rejected(REASON_NOT_LABELS);
  const unique = uniqueNonEmpty(labels.map((l) => l ?? ""));
  if (unique.length === 0) return accepted(null);
  return accepted(unique, missingLabels(col, unique));
}

function uniqueNonEmpty(labels: unknown[]): string[] {
  const unique = new Set<string>();
  for (const l of labels) {
    if (typeof l === "string" && l !== "") unique.add(l);
  }
  return [...unique];
}

function missingLabels(col: Column, labels: string[]): string[] {
  const known = new Set(col.options.map((o) => o.label));
  return labels.filter((l) => !known.has(l));
}

function normalizeDate(input: unknown): NormalizeResult {
  if (typeof input !== "string") return rejected(REASON_NOT_STRING);
  if (input === "") return accepted(null);
  const iso = toIsoDate(input);
  return iso === null ? rejected(REASON_DATE) : accepted(iso);
}

function toIsoDate(s: string): string | null {
  const match = ISO_DATE.exec(s) ?? SLASH_DATE.exec(s);
  if (match === null) return null;
  const [year, month, day] = match.slice(1).map(Number);
  if (year === undefined || month === undefined || day === undefined) return null;
  const date = new Date(0);
  date.setUTCFullYear(year, month - 1, day);
  const exists = date.getUTCFullYear() === year && date.getUTCMonth() === month - 1 && date.getUTCDate() === day;
  if (!exists) return null;
  return [String(year).padStart(4, "0"), String(month).padStart(2, "0"), String(day).padStart(2, "0")].join("-");
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

function toPerson(v: unknown): Person | null {
  if (!isRecord(v)) return null;
  const { id, name } = v;
  if (typeof id !== "string") return null;
  if (name !== undefined && name !== null && typeof name !== "string") return null;
  return { id, name: name ?? "" };
}

function normalizePerson(input: unknown): NormalizeResult {
  if (!Array.isArray(input)) return rejected(REASON_NOT_PEOPLE);
  const items: unknown[] = input;
  const people = items.map(toPerson);
  if (!people.every((p): p is Person => p !== null)) return rejected(REASON_NOT_PEOPLE);
  if (people.length === 0) return accepted(null);
  if (people.some((p) => p.id === "")) return rejected(REASON_PERSON_ID);
  return accepted(people);
}

function normalizeLink(input: unknown): NormalizeResult {
  if (typeof input !== "string") return rejected(REASON_NOT_STRING);
  if (input === "") return accepted(null);
  if (!LINK_SCHEMES.some((scheme) => input.startsWith(scheme))) return rejected(REASON_LINK);
  return accepted(input);
}

// 表計算ソフトのクリップボードの形式。引用符内の改行・タブは 1 つのセルの中身として扱う。
export function parseTsv(text: string): string[][] {
  const rows: string[][] = [];
  let row: string[] = [];
  let cell = "";
  let quoted = false;
  for (let i = 0; i < text.length; i++) {
    const ch = text.charAt(i);
    if (quoted) {
      if (ch !== TSV_QUOTE) {
        cell += ch;
      } else if (text.charAt(i + 1) === TSV_QUOTE) {
        cell += TSV_QUOTE;
        i++;
      } else {
        quoted = false;
      }
    } else if (ch === TSV_QUOTE && cell === "") {
      quoted = true;
    } else if (ch === TSV_CELL_SEPARATOR) {
      row.push(cell);
      cell = "";
    } else if (ch === "\n" || (ch === "\r" && text.charAt(i + 1) === "\n")) {
      if (ch === "\r") i++;
      row.push(cell);
      rows.push(row);
      row = [];
      cell = "";
    } else {
      cell += ch;
    }
  }
  const endsWithLineBreak = row.length === 0 && cell === "" && rows.length > 0;
  if (!endsWithLineBreak) rows.push([...row, cell]);
  return rows;
}

export function toTsv(cells: string[][]): string {
  return cells.map((row) => row.map(quoteTsvCell).join(TSV_CELL_SEPARATOR)).join("\n");
}

function quoteTsvCell(cell: string): string {
  const needsQuote = cell.includes(TSV_QUOTE) || cell.includes(TSV_CELL_SEPARATOR) || cell.includes("\n") || cell.includes("\r");
  if (!needsQuote) return cell;
  return TSV_QUOTE + cell.replaceAll(TSV_QUOTE, TSV_QUOTE + TSV_QUOTE) + TSV_QUOTE;
}
