import { useState } from "react";
import "./ViewSettings.css";
import type { Column, Filter, FilterOp, Sort, View, ViewLayout } from "../api/types";

const TEXT_DIALOG = "ビューの設定";
const TEXT_NAME_LABEL = "ビューの名前";
const TEXT_LAYOUT_LABEL = "形式";
const TEXT_DATE_COLUMN_LABEL = "日付の列";
const TEXT_DATE_COLUMN_NONE = "選んでください";
const TEXT_FILTERS = "絞り込み";
const TEXT_SORTS = "並べ替え";
const TEXT_VISIBLE_COLUMNS = "表示する列";
const TEXT_ADD_FILTER = "絞り込みを追加";
const TEXT_ADD_SORT = "並べ替えを追加";
const TEXT_REMOVE = "削除";
const TEXT_COLUMN_LABEL = "列";
const TEXT_OP_LABEL = "条件";
const TEXT_VALUE_LABEL = "値";
const TEXT_DESCENDING = "降順";
const TEXT_SAVE = "保存";
const TEXT_CLOSE = "閉じる";
const TEXT_NO_VISIBLE_COLUMN = "表示する列を 1 つ以上選んでください";

const LAYOUT_LABELS: Record<ViewLayout, string> = { grid: "表形式", calendar: "カレンダー形式" };
const FILTER_OP_LABELS: Record<FilterOp, string> = {
  equals: "等しい",
  contains: "含む",
  isEmpty: "空である",
  isNotEmpty: "空でない",
  before: "指定日より前",
  after: "指定日より後",
};
const DATE_ONLY_OPS: FilterOp[] = ["before", "after"];
const OPS_WITHOUT_VALUE: FilterOp[] = ["isEmpty", "isNotEmpty"];
const LAYOUTS = Object.keys(LAYOUT_LABELS) as ViewLayout[];
const FILTER_OPS = Object.keys(FILTER_OP_LABELS) as FilterOp[];

interface Props {
  view: View;
  columns: Column[];
  onSave: (view: View) => void;
  onClose: () => void;
}

function replaceAt<T>(items: T[], index: number, item: T): T[] {
  return items.map((old, i) => (i === index ? item : old));
}

function withoutAt<T>(items: T[], index: number): T[] {
  return items.filter((_, i) => i !== index);
}

function ColumnSelect(props: { columns: Column[]; value: string; onChange: (id: string) => void }): React.JSX.Element {
  return (
    <select aria-label={TEXT_COLUMN_LABEL} value={props.value} onChange={(event) => props.onChange(event.target.value)}>
      {props.columns.map((c) => (
        <option key={c.id} value={c.id}>
          {c.name}
        </option>
      ))}
    </select>
  );
}

// 日付以外の列には「指定日より前・後」を出さない。
function opsFor(column: Column | undefined): FilterOp[] {
  return column?.type === "date" ? FILTER_OPS : FILTER_OPS.filter((op) => !DATE_ONLY_OPS.includes(op));
}

// 全列を選んでいるときは、後から足した列も出るよう、空（全列を表示する）で保存する。
function toSaved(draft: View, columns: Column[]): View {
  const allSelected = columns.every((c) => draft.visibleColumnIds.includes(c.id));
  return { ...draft, name: draft.name.trim(), visibleColumnIds: allSelected ? [] : draft.visibleColumnIds };
}

export function ViewSettings({ view, columns, onSave, onClose }: Props): React.JSX.Element {
  // 保存済みの空（全列を表示する）は、全列を選んだ状態で編集する。
  const [draft, setDraft] = useState<View>({ ...view, visibleColumnIds: view.visibleColumnIds.length === 0 ? columns.map((c) => c.id) : view.visibleColumnIds });
  const noColumnSelected = draft.visibleColumnIds.length === 0;
  const dateColumns = columns.filter((c) => c.type === "date");
  const firstColumnId = columns[0]?.id ?? "";
  const change = (patch: Partial<View>): void => setDraft({ ...draft, ...patch });
  const columnOf = (id: string): Column | undefined => columns.find((c) => c.id === id);
  const setFilter = (index: number, filter: Filter): void => change({ filters: replaceAt(draft.filters, index, filter) });
  const setSort = (index: number, sort: Sort): void => change({ sorts: replaceAt(draft.sorts, index, sort) });
  const toggleVisible = (id: string): void =>
    change({ visibleColumnIds: draft.visibleColumnIds.includes(id) ? draft.visibleColumnIds.filter((v) => v !== id) : [...draft.visibleColumnIds, id] });

  return (
    <div role="dialog" className="dialog view-settings" aria-label={TEXT_DIALOG}>
      <input aria-label={TEXT_NAME_LABEL} value={draft.name} onChange={(event) => change({ name: event.target.value })} />
      <select aria-label={TEXT_LAYOUT_LABEL} value={draft.layout} onChange={(event) => change({ layout: event.target.value as ViewLayout })}>
        {LAYOUTS.map((l) => (
          <option key={l} value={l}>
            {LAYOUT_LABELS[l]}
          </option>
        ))}
      </select>
      {draft.layout === "calendar" && (
        <select aria-label={TEXT_DATE_COLUMN_LABEL} value={draft.dateColumnId} onChange={(event) => change({ dateColumnId: event.target.value })}>
          <option value="">{TEXT_DATE_COLUMN_NONE}</option>
          {dateColumns.map((c) => (
            <option key={c.id} value={c.id}>
              {c.name}
            </option>
          ))}
        </select>
      )}

      <fieldset>
        <legend>{TEXT_FILTERS}</legend>
        {draft.filters.map((filter, i) => (
          <div key={i} className="view-settings-row">
            <ColumnSelect columns={columns} value={filter.columnId} onChange={(columnId) => setFilter(i, { ...filter, columnId })} />
            <select aria-label={TEXT_OP_LABEL} value={filter.op} onChange={(event) => setFilter(i, { ...filter, op: event.target.value as FilterOp })}>
              {opsFor(columnOf(filter.columnId)).map((op) => (
                <option key={op} value={op}>
                  {FILTER_OP_LABELS[op]}
                </option>
              ))}
            </select>
            {!OPS_WITHOUT_VALUE.includes(filter.op) && (
              <input aria-label={TEXT_VALUE_LABEL} value={filter.value} onChange={(event) => setFilter(i, { ...filter, value: event.target.value })} />
            )}
            <button type="button" className="button-danger" onClick={() => change({ filters: withoutAt(draft.filters, i) })}>
              {TEXT_REMOVE}
            </button>
          </div>
        ))}
        <button type="button" onClick={() => change({ filters: [...draft.filters, { columnId: firstColumnId, op: "contains", value: "" }] })}>
          {TEXT_ADD_FILTER}
        </button>
      </fieldset>

      <fieldset>
        <legend>{TEXT_SORTS}</legend>
        {draft.sorts.map((sort, i) => (
          <div key={i} className="view-settings-row">
            <ColumnSelect columns={columns} value={sort.columnId} onChange={(columnId) => setSort(i, { ...sort, columnId })} />
            <label>
              <input type="checkbox" checked={sort.descending} onChange={(event) => setSort(i, { ...sort, descending: event.target.checked })} />
              {TEXT_DESCENDING}
            </label>
            <button type="button" className="button-danger" onClick={() => change({ sorts: withoutAt(draft.sorts, i) })}>
              {TEXT_REMOVE}
            </button>
          </div>
        ))}
        <button type="button" onClick={() => change({ sorts: [...draft.sorts, { columnId: firstColumnId, descending: false }] })}>
          {TEXT_ADD_SORT}
        </button>
      </fieldset>

      <fieldset>
        <legend>{TEXT_VISIBLE_COLUMNS}</legend>
        {columns.map((c) => (
          <label key={c.id}>
            <input type="checkbox" checked={draft.visibleColumnIds.includes(c.id)} onChange={() => toggleVisible(c.id)} />
            {c.name}
          </label>
        ))}
      </fieldset>

      {noColumnSelected && <p role="alert">{TEXT_NO_VISIBLE_COLUMN}</p>}
      <div className="view-settings-actions">
        <button type="button" disabled={draft.name.trim() === "" || noColumnSelected} onClick={() => onSave(toSaved(draft, columns))} className="button-primary">
          {TEXT_SAVE}
        </button>
        <button type="button" onClick={onClose}>
          {TEXT_CLOSE}
        </button>
      </div>
    </div>
  );
}
