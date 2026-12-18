import "@glideapps/glide-data-grid/dist/index.css";
import { CompactSelection, DataEditor, GridCellKind } from "@glideapps/glide-data-grid";
import type { EditableGridCell, GridCell, GridColumn, GridSelection, Item } from "@glideapps/glide-data-grid";
import { useMemo, useState } from "react";
import type { ClipboardEvent, KeyboardEvent } from "react";
import type { CellResult, CellValue, Column, ColumnType, Person, Row } from "../../api/types";
import { useCanEdit } from "../../auth/useMe";
import { MAX_ROWS } from "../../limits";
import { asText, parseTsv, toTsv } from "../cellValues";
import { parseCellText, toCellChange } from "../cellText";
import { classifyFailure } from "../failure";
import { maxRowsInView, planPaste } from "../pastePlan";
import { applyPaste } from "../pasteToTable";
import { useTable } from "../useTable";
import type { UseTable } from "../useTable";
import { applyView } from "../viewQuery";
import { ColumnMenu } from "./ColumnMenu";
import { createDrawCell } from "./drawCell";
import { GRID_HEADER_HEIGHT_PX, GRID_ROW_HEIGHT_PX, gridTheme } from "./gridTheme";
import { PersonPicker } from "./PersonPicker";
import { problemNotices, splitResults } from "./problemNotices";
import { TEXT_ACTION_FAILED, TEXT_LOADING, TEXT_LOAD_ERROR, TEXT_PERMISSION_LOST } from "../../text";

const TEXT_IN_TRASH = "ゴミ箱にあります";
const TEXT_ROW_LIMIT = `行は ${MAX_ROWS} 行までです`;
const TEXT_PASTE_TRUNCATED = `${MAX_ROWS} 行の上限に達したため、一部を貼り付けませんでした`;
const TEXT_PASTE_INTERRUPTED = "貼り付けは途中までしか反映されていません";
const TEXT_ADD_ROW = "行を追加";
const TEXT_OPEN_ROW = "行の詳細";
const TEXT_DELETE_ROWS = "選んだ行を削除";
const TEXT_UNDO = "元に戻す";
const TEXT_ADD_COLUMN = "列を追加";
const TEXT_DISMISS = "閉じる";
const EDIT_PROBLEMS = { conflict: "他の人の変更と衝突しました。最新の値を表示しています", invalid: "変更しなかったセルがあります" };
const UNDO_PROBLEMS = { conflict: "取り消せなかったセルがあります（他の人が変更しています）", invalid: "取り消せなかったセルがあります" };

const GRID_HEIGHT_PX = 600;
const COLUMN_WIDTH_PX = 180;
const UNDO_KEY = "z";
const EDITING_TAGS = ["INPUT", "TEXTAREA", "SELECT"];

const EMPTY_SELECTION: GridSelection = { columns: CompactSelection.empty(), rows: CompactSelection.empty() };

function cellValue(row: Row, column: Column): CellValue {
  return row.cells[column.id]?.value ?? null;
}

function currentPeople(row: Row, column: Column): Person[] {
  const value = cellValue(row, column);
  return Array.isArray(value) ? value.filter((v): v is Person => typeof v !== "string") : [];
}

function isEditingText(target: EventTarget): boolean {
  return target instanceof HTMLElement && (EDITING_TAGS.includes(target.tagName) || target.isContentEditable);
}

function selectedGrid(selection: GridSelection, rows: Row[], columns: Column[]): string[][] {
  const range = selection.current?.range;
  if (range === undefined) return [];
  const cols = columns.slice(range.x, range.x + range.width);
  return rows.slice(range.y, range.y + range.height).map((row) => cols.map((c) => asText(c, cellValue(row, c)) ?? ""));
}

interface ViewProps {
  table: UseTable;
  rows: Row[]; // 表示する行（並び順どおり）。貼り付け・コピー・描画・行の削除は、この並びを基準にする
  columns: Column[]; // 表示する列
  inTrash: boolean;
  onOpenRow?: (rowId: string) => void; // 指定すると、行を 1 つ選んでいるときに行の詳細を開くボタンを出す（閲覧専用でも出す）
}

// 表示する行と列を props で受ける。ビューの絞り込みと並べ替えは、呼び出し側が applyView して渡す。
export function TableGridView({ table, rows, columns, inTrash, onOpenRow }: ViewProps): React.JSX.Element {
  const canEditRole = useCanEdit();
  const [permissionLost, setPermissionLost] = useState(false);
  const [notices, setNotices] = useState<string[]>([]);
  const [selection, setSelection] = useState<GridSelection>(EMPTY_SELECTION);
  const [columnMenu, setColumnMenu] = useState<{ column: Column | null } | null>(null);
  const [personCell, setPersonCell] = useState<{ row: Row; column: Column } | null>(null);

  const readOnly = !canEditRole || permissionLost || inTrash;
  const gridColumns: GridColumn[] = columns.map((c) => ({ id: c.id, title: c.name, width: COLUMN_WIDTH_PX, hasMenu: !readOnly }));

  const failureNotice = (error: unknown): string => {
    const kind = classifyFailure(error);
    if (kind === "permissionLost") setPermissionLost(true);
    return kind === "rowLimit" ? TEXT_ROW_LIMIT : kind === "permissionLost" ? TEXT_PERMISSION_LOST : TEXT_ACTION_FAILED;
  };
  const run = async (action: () => Promise<void>): Promise<void> => {
    try {
      await action();
    } catch (error) {
      setNotices([failureNotice(error)]);
    }
  };
  const showProblems = (results: CellResult[], texts: typeof EDIT_PROBLEMS): void => {
    setNotices(problemNotices(columns, splitResults(results), texts));
  };

  const changeCell = (row: Row, column: Column, value: CellValue): Promise<void> =>
    run(async () => showProblems(await table.changeCells([toCellChange(row, column, value)]), EDIT_PROBLEMS));

  const editCell = (cell: Item, text: string): Promise<void> => {
    const [col, rowIndex] = cell;
    const column = columns[col];
    const row = rows[rowIndex];
    if (column === undefined || row === undefined) return Promise.resolve();
    const parsed = parseCellText(column, text);
    if (!parsed.ok) {
      showProblems([{ rowId: row.id, columnId: column.id, status: "invalid", message: parsed.message }], EDIT_PROBLEMS);
      return Promise.resolve();
    }
    return changeCell(row, column, parsed.value);
  };

  const undo = (): Promise<void> =>
    run(async () => {
      const { conflicts, invalid } = await table.undo();
      setNotices(problemNotices(columns, { conflicts, invalid }, UNDO_PROBLEMS));
    });

  const paste = (event: ClipboardEvent<HTMLDivElement>): void => {
    const range = selection.current?.range;
    if (readOnly || range === undefined || isEditingText(event.target)) return;
    event.preventDefault();
    const grid = parseTsv(event.clipboardData.getData("text/plain"));
    const totalRowCount = table.snapshot?.rows.length ?? rows.length;
    const maxRows = maxRowsInView({ maxRows: MAX_ROWS, totalRowCount, shownRowCount: rows.length });
    const plan = planPaste({ grid, startRow: range.y, startCol: range.x, rows, visibleColumns: columns, maxRows });
    void run(async () => {
      const { results, failure } = await applyPaste({ plan, rows, columns, table });
      const problems = problemNotices(columns, splitResults(results), EDIT_PROBLEMS);
      const truncated = plan.truncated ? [TEXT_PASTE_TRUNCATED] : [];
      const failed = failure === undefined ? [] : [TEXT_PASTE_INTERRUPTED, failureNotice(failure)];
      setNotices([...problems, ...truncated, ...failed]);
    });
  };

  const copy = (event: ClipboardEvent<HTMLDivElement>): void => {
    const grid = selectedGrid(selection, rows, columns);
    if (grid.length === 0 || isEditingText(event.target)) return;
    event.preventDefault();
    event.clipboardData.setData("text/plain", toTsv(grid));
  };

  const keyDown = (event: KeyboardEvent<HTMLDivElement>): void => {
    const isUndoKey = (event.ctrlKey || event.metaKey) && !event.shiftKey && event.key.toLowerCase() === UNDO_KEY;
    if (readOnly || !isUndoKey || isEditingText(event.target)) return;
    event.preventDefault();
    void undo();
  };

  const getCellContent = ([col, rowIndex]: Item): GridCell => {
    const column = columns[col];
    const row = rows[rowIndex];
    const text = column === undefined || row === undefined ? "" : (asText(column, cellValue(row, column)) ?? "");
    const picksPerson = column?.type === "person";
    return {
      kind: GridCellKind.Text,
      data: text,
      displayData: text,
      allowOverlay: !readOnly && !picksPerson,
      readonly: readOnly || picksPerson,
    };
  };

  const activateCell = ([col, rowIndex]: Item): void => {
    const column = columns[col];
    const row = rows[rowIndex];
    if (!readOnly && column?.type === "person" && row !== undefined) setPersonCell({ row, column });
  };

  const moveColumn = (from: number, to: number): void => {
    const visibleIds = columns.map((c) => c.id);
    const [moved] = visibleIds.splice(from, 1);
    if (moved === undefined) return;
    visibleIds.splice(to, 0, moved);
    // 表示していない列の位置は変えず、表示中の列の並びだけを入れ替える
    const shown = new Set(visibleIds);
    const reordered = [...visibleIds];
    const allIds = (table.snapshot?.table.columns ?? columns).map((c) => c.id);
    const ids = allIds.map((id) => (shown.has(id) ? (reordered.shift() ?? id) : id));
    void run(async () => void (await table.reorderColumns(ids)));
  };

  const submitColumn = (input: { name: string; type: ColumnType }): void => {
    const target = columnMenu?.column ?? null;
    setColumnMenu(null);
    void run(async () => void (target === null ? await table.addColumn(input) : await table.updateColumn(target.id, input)));
  };

  const deleteColumn = (): void => {
    const target = columnMenu?.column ?? null;
    setColumnMenu(null);
    if (target !== null) void run(() => table.deleteColumn(target.id));
  };

  const deleteSelectedRows = (): void => {
    const ids = selection.rows.toArray().flatMap((i) => (rows[i] === undefined ? [] : [rows[i].id]));
    setSelection(EMPTY_SELECTION);
    void run(async () => {
      for (const id of ids) await table.deleteRow(id);
    });
  };

  const submitPeople = (people: Person[]): void => {
    const target = personCell;
    setPersonCell(null);
    if (target !== null) void changeCell(target.row, target.column, people.length === 0 ? null : people);
  };

  const selectedRowId = selection.rows.length === 1 ? rows[selection.rows.first() ?? -1]?.id : undefined;

  return (
    <div onKeyDown={keyDown} onCopy={copy} onPaste={paste}>
      {inTrash && <p role="alert">{TEXT_IN_TRASH}</p>}
      {permissionLost && <p role="alert">{TEXT_PERMISSION_LOST}</p>}
      {notices.map((notice) => (
        <p key={notice} role="alert">
          {notice}
          <button type="button" onClick={() => setNotices([])}>
            {TEXT_DISMISS}
          </button>
        </p>
      ))}
      {!readOnly && (
        <div>
          <button type="button" onClick={() => void run(async () => void (await table.addRow()))}>
            {TEXT_ADD_ROW}
          </button>
          <button type="button" disabled={selection.rows.length === 0} onClick={deleteSelectedRows}>
            {TEXT_DELETE_ROWS}
          </button>
          <button type="button" onClick={() => void undo()}>
            {TEXT_UNDO}
          </button>
          <button type="button" onClick={() => setColumnMenu({ column: null })}>
            {TEXT_ADD_COLUMN}
          </button>
        </div>
      )}
      {onOpenRow !== undefined && selectedRowId !== undefined && (
        <button type="button" onClick={() => onOpenRow(selectedRowId)}>
          {TEXT_OPEN_ROW}
        </button>
      )}
      {columnMenu !== null && (
        <ColumnMenu
          key={columnMenu.column?.id ?? ""}
          column={columnMenu.column}
          onSubmit={submitColumn}
          onDelete={deleteColumn}
          onClose={() => setColumnMenu(null)}
        />
      )}
      {personCell !== null && (
        <PersonPicker
          value={currentPeople(personCell.row, personCell.column)}
          onSubmit={submitPeople}
          onCancel={() => setPersonCell(null)}
        />
      )}
      <DataEditor
        columns={gridColumns}
        rows={rows.length}
        getCellContent={getCellContent}
        onCellEdited={(cell: Item, newValue: EditableGridCell) => {
          if (!readOnly && newValue.kind === GridCellKind.Text) void editCell(cell, newValue.data);
        }}
        onCellActivated={activateCell}
        onHeaderMenuClick={(col) => setColumnMenu({ column: columns[col] ?? null })}
        onColumnMoved={readOnly ? undefined : moveColumn}
        gridSelection={selection}
        onGridSelectionChange={setSelection}
        theme={gridTheme}
        drawCell={createDrawCell(columns, rows)}
        verticalBorder={false}
        rowHeight={GRID_ROW_HEIGHT_PX}
        headerHeight={GRID_HEADER_HEIGHT_PX}
        rowMarkers="both"
        keybindings={{ copy: false, paste: false }}
        width="100%"
        height={GRID_HEIGHT_PX}
      />
    </div>
  );
}

// 表の全行・全列を出す。ビューごとの絞り込みを使うときは、TableGridView に applyView の結果を渡す。
export function TableGrid(props: { tableId: string }): React.JSX.Element {
  const table = useTable(props.tableId);
  const snapshot = table.snapshot;
  const columns = snapshot?.table.columns;
  const rows = useMemo(
    () => (snapshot === undefined || columns === undefined ? [] : applyView({ filters: [], sorts: [] }, columns, snapshot.rows)),
    [columns, snapshot],
  );
  if (table.isPending) return <p>{TEXT_LOADING}</p>;
  if (table.isError || snapshot === undefined || columns === undefined) return <p>{TEXT_LOAD_ERROR}</p>;
  return <TableGridView table={table} rows={rows} columns={columns} inTrash={snapshot.table.inTrash} />;
}
