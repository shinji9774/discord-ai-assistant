import { generateKeyBetween } from "fractional-indexing";
import { useMemo, useState } from "react";
import { ApiError } from "../api/types";
import type { Column, Row, View } from "../api/types";
import { useCanEdit } from "../auth/useMe";
import { CalendarView } from "./calendar/CalendarView";
import { classifyFailure } from "./failure";
import { TableGridView } from "./grid/TableGrid";
import { RowDetail } from "./RowDetail";
import { useTable } from "./useTable";
import type { UseTable } from "./useTable";
import { visibleColumnsOf } from "./visibleColumns";
import { useViewMutations } from "./viewMutations";
import { applyView } from "./viewQuery";
import { ViewSettings } from "./ViewSettings";
import "./TableViews.css";
import { TEXT_ACTION_FAILED, TEXT_LOADING, TEXT_LOAD_ERROR, TEXT_PERMISSION_LOST } from "../text";

const TEXT_ADD_VIEW = "ビューを追加";
const TEXT_VIEW_SETTINGS = "ビューの設定";
const TEXT_NEW_VIEW_NAME = "新しいビュー";
const TEXT_OPEN_TABLE = "表を開く";
const TABLE_PAGE_PATH = "/tables";
const TAB_ICON_SIZE_PX = 14;

function TableIcon(): React.JSX.Element {
  return (
    <svg
      className="view-tab-icon"
      width={TAB_ICON_SIZE_PX}
      height={TAB_ICON_SIZE_PX}
      viewBox="0 0 14 14"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.2"
      strokeLinecap="round"
      aria-hidden="true"
    >
      <rect x="1.5" y="2.5" width="11" height="9" rx="2" />
      <path d="M1.5 6h11M5.5 2.5v9" />
    </svg>
  );
}

// ビューが 1 つも無い表は、絞り込みも並べ替えも無い表形式で全列を出す。
const NO_VIEW_QUERY = { filters: [], sorts: [] };

function isNotFound(error: unknown): boolean {
  return error instanceof ApiError && error.body.code === "not_found";
}

interface BodyProps {
  table: UseTable;
  views: View[];
  columns: Column[];
  rows: Row[];
  inTrash: boolean;
}

function TableViewsBody({ table, views, columns, rows, inTrash }: BodyProps): React.JSX.Element {
  const mutations = useViewMutations(table.snapshot?.table.id ?? "");
  const canEditRole = useCanEdit();
  const [activeViewId, setActiveViewId] = useState<string | null>(null);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [detailRowId, setDetailRowId] = useState<string | null>(null);
  const [permissionLost, setPermissionLost] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);

  const canEdit = canEditRole && !permissionLost && !inTrash;
  const activeView = views.find((v) => v.id === activeViewId) ?? views[0];
  const shownRows = useMemo(() => applyView(activeView ?? NO_VIEW_QUERY, columns, rows), [activeView, columns, rows]);
  const detailRow = rows.find((r) => r.id === detailRowId);

  const run = async (action: () => Promise<void>): Promise<void> => {
    try {
      await action();
      setNotice(null);
    } catch (error) {
      const lost = classifyFailure(error) === "permissionLost";
      if (lost) setPermissionLost(true);
      setNotice(lost ? TEXT_PERMISSION_LOST : TEXT_ACTION_FAILED);
    }
  };

  const addView = (): Promise<void> =>
    run(async () => {
      const last = views[views.length - 1];
      const created = await mutations.createView({
        name: TEXT_NEW_VIEW_NAME,
        layout: "grid",
        filters: [],
        sorts: [],
        visibleColumnIds: [], // 空は全列を表示する（列を足しても、このビューに出る）
        dateColumnId: "",
        order: generateKeyBetween(last?.order ?? null, null),
      });
      setActiveViewId(created.id);
    });

  const saveView = (view: View): Promise<void> =>
    run(async () => {
      await mutations.updateView(view);
      setSettingsOpen(false);
    });

  return (
    <div className="table-views-body">
      {notice !== null && <p role="alert">{notice}</p>}
      <div role="tablist" className="view-tabs">
        {views.map((v) => (
          <button key={v.id} type="button" role="tab" aria-selected={v.id === activeView?.id} onClick={() => setActiveViewId(v.id)}>
            <TableIcon />
            <span className="view-tab-name">{v.name}</span>
          </button>
        ))}
        {canEdit && (
          <button type="button" className="view-tabs-action" onClick={() => void addView()}>
            {TEXT_ADD_VIEW}
          </button>
        )}
        {canEdit && activeView !== undefined && (
          <button type="button" className="view-tabs-action" onClick={() => setSettingsOpen(true)}>
            {TEXT_VIEW_SETTINGS}
          </button>
        )}
      </div>
      {canEdit && settingsOpen && activeView !== undefined && (
        <ViewSettings key={activeView.id} view={activeView} columns={columns} onSave={(v) => void saveView(v)} onClose={() => setSettingsOpen(false)} />
      )}
      {activeView?.layout === "calendar" ? (
        <CalendarView view={activeView} columns={columns} rows={shownRows} onSelectRow={setDetailRowId} />
      ) : (
        <TableGridView
          key={activeView?.id ?? ""}
          table={table}
          rows={shownRows}
          columns={visibleColumnsOf(activeView, columns)}
          inTrash={inTrash}
          onOpenRow={setDetailRowId}
        />
      )}
      {detailRow !== undefined && (
        <RowDetail
          table={table}
          row={detailRow}
          columns={columns}
          canEdit={canEdit}
          onPermissionLost={() => setPermissionLost(true)}
          onClose={() => setDetailRowId(null)}
        />
      )}
    </div>
  );
}

// 表のビューをタブで切り替えて出す。embedded（ページへの埋め込み）では、表がゴミ箱にあるか存在しなければ何も描画しない（5.8）。
export function TableViews(props: { tableId: string; embedded?: boolean }): React.JSX.Element | null {
  const { tableId, embedded = false } = props;
  const table = useTable(tableId);
  const snapshot = table.snapshot;

  if (table.isPending) return <p>{TEXT_LOADING}</p>;
  if (embedded && isNotFound(table.error)) return null;
  if (table.isError || snapshot === undefined) return <p>{TEXT_LOAD_ERROR}</p>;
  if (embedded && snapshot.table.inTrash) return null;
  return (
    <section className={embedded ? "card table-views table-views-embedded" : "table-views"}>
      <div className="page-header">
        <h2>{snapshot.table.name}</h2>
        {embedded && <a href={`${TABLE_PAGE_PATH}/${tableId}`}>{TEXT_OPEN_TABLE}</a>}
      </div>
      <TableViewsBody
        table={table}
        views={snapshot.views}
        columns={snapshot.table.columns}
        rows={snapshot.rows}
        inTrash={snapshot.table.inTrash}
      />
    </section>
  );
}
