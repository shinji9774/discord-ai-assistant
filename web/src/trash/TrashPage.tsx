import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useWorkspaceApi } from "../api/WorkspaceApiProvider";
import type { TrashItem, TrashKind } from "../api/types";
import { useCanEdit } from "../auth/useMe";
import { PAGES_QUERY_KEY } from "../pages/PageList";
import { classifyFailure } from "../tables/failure";
import { tableListQueryKey } from "../tables/tableList";
import { tableQueryKey } from "../tables/useTable";
import { TEXT_ACTION_FAILED, TEXT_LOADING, TEXT_LOAD_ERROR, TEXT_NAV_TRASH, TEXT_PERMISSION_LOST } from "../text";
import "./TrashPage.css";

const TRASH_QUERY_KEY = ["trash"];

const DISPLAY_LOCALE = "ja-JP";
const DISPLAY_TIME_ZONE = "Asia/Tokyo";

const TEXT_LIST_LABEL = "ゴミ箱";
const TEXT_EMPTY = "ゴミ箱は空です";
const TEXT_RESTORE = "戻す";
const TEXT_DELETED_BY = "削除した人";
const TEXT_DELETED_AT = "削除日時";
const TEXT_PURGE_ON = "完全に消える日";
const KIND_LABELS: Record<TrashKind, string> = { page: "ページ", table: "表" };

const dateTimeFormat = new Intl.DateTimeFormat(DISPLAY_LOCALE, {
  timeZone: DISPLAY_TIME_ZONE,
  dateStyle: "medium",
  timeStyle: "short",
});
const dateFormat = new Intl.DateTimeFormat(DISPLAY_LOCALE, { timeZone: DISPLAY_TIME_ZONE, dateStyle: "medium" });

function deletedAtText(item: TrashItem): string {
  return dateTimeFormat.format(new Date(item.deletedAt));
}

function purgeOnText(item: TrashItem): string {
  return dateFormat.format(new Date(item.purgeAt));
}

function TrashRow(props: { item: TrashItem; canEdit: boolean; onRestore: () => void }): React.JSX.Element {
  const { item } = props;
  return (
    <li className="item-row">
      <span className="trash-kind">{KIND_LABELS[item.kind]}</span>
      <span className="item-row-main">{item.name}</span>
      <span className="trash-meta">{`${TEXT_DELETED_BY}: ${item.deletedBy.name}`}</span>
      <span className="trash-meta">{`${TEXT_DELETED_AT}: ${deletedAtText(item)}`}</span>
      <span className="trash-meta">{`${TEXT_PURGE_ON}: ${purgeOnText(item)}`}</span>
      {props.canEdit && (
        <button type="button" className="item-row-action" onClick={props.onRestore}>
          {TEXT_RESTORE}
        </button>
      )}
    </li>
  );
}

export function TrashPage(): React.JSX.Element {
  const api = useWorkspaceApi();
  const roleCanEdit = useCanEdit();
  const queryClient = useQueryClient();
  const [actionFailed, setActionFailed] = useState(false);
  const [permissionLost, setPermissionLost] = useState(false);
  const canEdit = roleCanEdit && !permissionLost;
  const trashQuery = useQuery({ queryKey: TRASH_QUERY_KEY, queryFn: () => api.listTrash() });

  const invalidate = (key: readonly string[]): Promise<void> => queryClient.invalidateQueries({ queryKey: key });
  const restore = useMutation({
    mutationFn: async (item: TrashItem) => {
      if (item.kind === "page") {
        await api.restorePage(item.id);
        return;
      }
      await api.restoreTable(item.id);
    },
    onSuccess: async (_, item) => {
      setActionFailed(false);
      const affected =
        item.kind === "page" ? [PAGES_QUERY_KEY] : [tableListQueryKey, tableQueryKey(item.id)];
      await Promise.all([TRASH_QUERY_KEY, ...affected].map(invalidate));
    },
    onError: (error) => {
      if (classifyFailure(error) === "permissionLost") {
        setPermissionLost(true);
        return;
      }
      setActionFailed(true);
    },
  });

  if (trashQuery.isPending) {
    return <p>{TEXT_LOADING}</p>;
  }
  if (trashQuery.data === undefined) {
    return <p role="alert">{TEXT_LOAD_ERROR}</p>;
  }

  return (
    <main>
      <div className="page-header">
        <h1>{TEXT_NAV_TRASH}</h1>
      </div>
      {permissionLost && <p role="alert">{TEXT_PERMISSION_LOST}</p>}
      {actionFailed && <p role="alert">{TEXT_ACTION_FAILED}</p>}
      {trashQuery.data.length === 0 && <p className="empty-state">{TEXT_EMPTY}</p>}
      <ul className="item-list" aria-label={TEXT_LIST_LABEL}>
        {trashQuery.data.map((item) => (
          <TrashRow key={`${item.kind}:${item.id}`} item={item} canEdit={canEdit} onRestore={() => restore.mutate(item)} />
        ))}
      </ul>
    </main>
  );
}
