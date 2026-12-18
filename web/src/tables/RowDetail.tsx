import { useState } from "react";
import type { Column, Row } from "../api/types";
import { asText } from "./cellValues";
import { parseCellText, toCellChange } from "./cellText";
import { classifyFailure } from "./failure";
import { problemNotices, splitResults } from "./grid/problemNotices";
import type { UseTable } from "./useTable";
import { TEXT_ACTION_FAILED } from "../text";
import "./RowDetail.css";

const TEXT_DIALOG = "行の詳細";
const TEXT_CLOSE = "閉じる";
const EDIT_PROBLEMS = { conflict: "他の人の変更と衝突しました。最新の値を表示しています", invalid: "変更しなかったセルがあります" };

interface Props {
  table: UseTable;
  row: Row;
  columns: Column[]; // 表のすべての列（ビューで隠している列も含む）
  canEdit: boolean;
  onPermissionLost: () => void;
  onClose: () => void;
}

interface FieldProps {
  column: Column;
  row: Row;
  readOnly: boolean;
  onCommit: (column: Column, text: string) => Promise<void>;
}

function RowDetailField({ column, row, readOnly, onCommit }: FieldProps): React.JSX.Element {
  const text = asText(column, row.cells[column.id]?.value ?? null) ?? "";
  const [draft, setDraft] = useState<string | null>(null);
  const commit = async (): Promise<void> => {
    if (draft === null || draft === text) return setDraft(null);
    await onCommit(column, draft);
    setDraft(null);
  };
  return (
    <label className="row-detail-field">
      {column.name}
      <input value={draft ?? text} readOnly={readOnly} onChange={(event) => setDraft(event.target.value)} onBlur={() => void commit()} />
    </label>
  );
}

// 行のすべての列の値を出す。編集できる人は、セルを書き換えて確定（フォーカスを外す）すると保存する。
export function RowDetail({ table, row, columns, canEdit, onPermissionLost, onClose }: Props): React.JSX.Element {
  const [notices, setNotices] = useState<string[]>([]);

  const commit = async (column: Column, text: string): Promise<void> => {
    const parsed = parseCellText(column, text);
    if (!parsed.ok) {
      setNotices(problemNotices(columns, splitResults([{ rowId: row.id, columnId: column.id, status: "invalid", message: parsed.message }]), EDIT_PROBLEMS));
      return;
    }
    try {
      const results = await table.changeCells([toCellChange(row, column, parsed.value)]);
      setNotices(problemNotices(columns, splitResults(results), EDIT_PROBLEMS));
    } catch (error) {
      if (classifyFailure(error) === "permissionLost") onPermissionLost();
      setNotices([TEXT_ACTION_FAILED]);
    }
  };

  return (
    <div role="dialog" className="dialog row-detail" aria-label={TEXT_DIALOG}>
      {notices.map((notice) => (
        <p key={notice} role="alert">
          {notice}
        </p>
      ))}
      {columns.map((column) => (
        <RowDetailField key={column.id} column={column} row={row} readOnly={!canEdit || column.type === "person"} onCommit={commit} />
      ))}
      <div className="row-detail-actions">
        <button type="button" onClick={onClose}>
          {TEXT_CLOSE}
        </button>
      </div>
    </div>
  );
}
