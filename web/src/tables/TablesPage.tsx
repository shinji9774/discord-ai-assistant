import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router";
import { useWorkspaceApi } from "../api/WorkspaceApiProvider";
import type { PageSummary, TableSummary } from "../api/types";
import { useCanEdit } from "../auth/useMe";
import { classifyFailure } from "./failure";
import { tableListQueryKey, useTableList } from "./tableList";
import { tableQueryKey } from "./useTable";
import { TEXT_ACTION_FAILED, TEXT_LOADING, TEXT_LOAD_ERROR, TEXT_NAV_TABLES, TEXT_PERMISSION_LOST, titleOrUntitled } from "../text";

const TEXT_NEW_TABLE_NAME_LABEL = "新しい表の名前";
const TEXT_NEW_TABLE = "表を作成";
const TEXT_DELETE = "削除";
const TEXT_DELETE_CONFIRM = "この表をゴミ箱に移しますか";
const TEXT_DELETE_EXECUTE = "削除する";
const TEXT_CANCEL = "キャンセル";
const TEXT_NO_PLACEMENTS = "この表を配置しているページはありません";

function placementsText(count: number): string {
  return `${count} 件のページに配置されています`;
}

interface Confirming {
  tableId: string;
  placements: PageSummary[];
}

interface RowProps {
  table: TableSummary;
  canEdit: boolean;
  confirming: Confirming | null;
  onAskDelete: () => void;
  onCancelDelete: () => void;
  onDelete: () => void;
}

function PlacementsSummary(props: { placements: PageSummary[] }): React.JSX.Element {
  if (props.placements.length === 0) {
    return <span>{TEXT_NO_PLACEMENTS}</span>;
  }
  return (
    <>
      <span>{placementsText(props.placements.length)}</span>
      <ul>
        {props.placements.map((page) => (
          <li key={page.id}>{titleOrUntitled(page.title)}</li>
        ))}
      </ul>
    </>
  );
}

function TableRow(props: RowProps): React.JSX.Element {
  return (
    <li className="item-row">
      <Link className="item-row-main" to={`/tables/${props.table.id}`}>{props.table.name}</Link>
      {props.canEdit && props.confirming === null && (
        <button type="button" className="item-row-action button-danger" onClick={props.onAskDelete}>
          {TEXT_DELETE}
        </button>
      )}
      {props.canEdit && props.confirming !== null && (
        <span role="alertdialog" aria-label={TEXT_DELETE_CONFIRM}>
          <span>{TEXT_DELETE_CONFIRM}</span>
          <PlacementsSummary placements={props.confirming.placements} />
          <button type="button" className="button-danger" onClick={props.onDelete}>
            {TEXT_DELETE_EXECUTE}
          </button>
          <button type="button" onClick={props.onCancelDelete}>
            {TEXT_CANCEL}
          </button>
        </span>
      )}
    </li>
  );
}

export function TablesPage(): React.JSX.Element {
  const api = useWorkspaceApi();
  const roleCanEdit = useCanEdit();
  const queryClient = useQueryClient();
  const tablesQuery = useTableList();
  const [newName, setNewName] = useState("");
  const [confirming, setConfirming] = useState<Confirming | null>(null);
  const [actionFailed, setActionFailed] = useState(false);
  const [permissionLost, setPermissionLost] = useState(false);
  const canEdit = roleCanEdit && !permissionLost;

  const refresh = (): Promise<void> => queryClient.invalidateQueries({ queryKey: tableListQueryKey });
  const handleError = (error: unknown): void => {
    if (classifyFailure(error) === "permissionLost") {
      setPermissionLost(true);
      return;
    }
    setActionFailed(true);
  };

  const create = useMutation({
    mutationFn: (name: string) => api.createTable(name),
    onSuccess: () => {
      setNewName("");
      setActionFailed(false);
      return refresh();
    },
    onError: handleError,
  });
  const askDelete = useMutation({
    mutationFn: (tableId: string) => api.placements(tableId),
    onSuccess: (placements, tableId) => {
      setActionFailed(false);
      setConfirming({ tableId, placements });
    },
    onError: handleError,
  });
  const trash = useMutation({
    mutationFn: (tableId: string) => api.trashTable(tableId),
    onSuccess: (_, tableId) => {
      setConfirming(null);
      setActionFailed(false);
      void queryClient.invalidateQueries({ queryKey: tableQueryKey(tableId) });
      return refresh();
    },
    onError: handleError,
  });

  if (tablesQuery.isPending) {
    return <p>{TEXT_LOADING}</p>;
  }
  if (tablesQuery.data === undefined) {
    return <p role="alert">{TEXT_LOAD_ERROR}</p>;
  }

  const trimmedName = newName.trim();

  return (
    <main>
      <div className="page-header">
        <h1>{TEXT_NAV_TABLES}</h1>
      </div>
      {canEdit && (
        <form
          className="toolbar"
          onSubmit={(e) => {
            e.preventDefault();
            create.mutate(trimmedName);
          }}
        >
          <label>
            {TEXT_NEW_TABLE_NAME_LABEL}
            <input type="text" value={newName} onChange={(e) => setNewName(e.target.value)} />
          </label>
          <button type="submit" className="button-primary" disabled={trimmedName === ""}>
            {TEXT_NEW_TABLE}
          </button>
        </form>
      )}
      {permissionLost && <p role="alert">{TEXT_PERMISSION_LOST}</p>}
      {actionFailed && <p role="alert">{TEXT_ACTION_FAILED}</p>}
      <ul className="item-list">
        {tablesQuery.data.map((table) => (
          <TableRow
            key={table.id}
            table={table}
            canEdit={canEdit}
            confirming={confirming?.tableId === table.id ? confirming : null}
            onAskDelete={() => askDelete.mutate(table.id)}
            onCancelDelete={() => setConfirming(null)}
            onDelete={() => trash.mutate(table.id)}
          />
        ))}
      </ul>
    </main>
  );
}
