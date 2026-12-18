import { DndContext, closestCenter } from "@dnd-kit/core";
import type { DragEndEvent } from "@dnd-kit/core";
import { SortableContext, arrayMove, useSortable, verticalListSortingStrategy } from "@dnd-kit/sortable";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useNavigate } from "react-router";
import { useWorkspaceApi } from "../api/WorkspaceApiProvider";
import type { PageSummary } from "../api/types";
import { useCanEdit } from "../auth/useMe";
import { orderAfterMove } from "./moveOrder";
import { TEXT_ACTION_FAILED, TEXT_LOADING, TEXT_LOAD_ERROR, TEXT_NAV_PAGES, titleOrUntitled } from "../text";
import "./PageList.css";

export const PAGES_QUERY_KEY = ["pages"];

const TEXT_FILTER_LABEL = "タイトルで絞り込む";
const TEXT_NEW_PAGE = "新しいページ";
const TEXT_DELETE = "削除";
const TEXT_DELETE_CONFIRM = "このページをゴミ箱に移しますか";
const TEXT_DELETE_EXECUTE = "削除する";
const TEXT_CANCEL = "キャンセル";
const TEXT_DRAG_HANDLE = "並べ替え";
const SYMBOL_DRAG_HANDLE = "⠿";

function pageTitle(page: PageSummary): string {
  return titleOrUntitled(page.title);
}

interface RowProps {
  page: PageSummary;
  canEdit: boolean;
  canDrag: boolean;
  confirming: boolean;
  onAskDelete: () => void;
  onCancelDelete: () => void;
  onDelete: () => void;
}

function PageRow(props: RowProps): React.JSX.Element {
  const sortable = useSortable({ id: props.page.id, disabled: !props.canDrag });
  const transform = sortable.transform;
  const style = {
    transform: transform === null ? undefined : `translate3d(${transform.x}px, ${transform.y}px, 0)`,
    transition: sortable.transition,
  };
  return (
    <li ref={sortable.setNodeRef} style={style} className="item-row">
      {props.canDrag && (
        <button type="button" className="drag-handle" aria-label={TEXT_DRAG_HANDLE} {...sortable.attributes} {...sortable.listeners}>
          {SYMBOL_DRAG_HANDLE}
        </button>
      )}
      <Link className="item-row-main" to={`/pages/${props.page.id}`}>{pageTitle(props.page)}</Link>
      {props.canEdit && !props.confirming && (
        <button type="button" className="item-row-action button-danger" onClick={props.onAskDelete}>
          {TEXT_DELETE}
        </button>
      )}
      {props.canEdit && props.confirming && (
        <span role="alertdialog" aria-label={TEXT_DELETE_CONFIRM}>
          <span>{TEXT_DELETE_CONFIRM}</span>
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

export function PageList(): React.JSX.Element {
  const api = useWorkspaceApi();
  const canEdit = useCanEdit();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [filter, setFilter] = useState("");
  const [confirmingId, setConfirmingId] = useState<string | null>(null);
  const [actionFailed, setActionFailed] = useState(false);
  const pagesQuery = useQuery({ queryKey: PAGES_QUERY_KEY, queryFn: () => api.listPages() });

  const refresh = (): Promise<void> => queryClient.invalidateQueries({ queryKey: PAGES_QUERY_KEY });

  const create = useMutation({
    mutationFn: () => api.createPage({}),
    onSuccess: (page) => navigate(`/pages/${page.id}`),
    onError: () => setActionFailed(true),
  });
  const trash = useMutation({
    mutationFn: (id: string) => api.trashPage(id),
    onSuccess: () => {
      setConfirmingId(null);
      setActionFailed(false);
      return refresh();
    },
    onError: () => setActionFailed(true),
  });
  const reorder = useMutation({
    mutationFn: (input: { id: string; order: string }) => api.reorderPage(input.id, input.order),
    onSuccess: () => setActionFailed(false),
    onError: () => setActionFailed(true),
    onSettled: refresh,
  });

  if (pagesQuery.isPending) {
    return <p>{TEXT_LOADING}</p>;
  }
  if (pagesQuery.data === undefined) {
    return <p role="alert">{TEXT_LOAD_ERROR}</p>;
  }

  const pages = pagesQuery.data;
  const visible = pages.filter((page) => pageTitle(page).includes(filter));
  // 絞り込み中は、全体の並びのどこへ置くか決められないので、ドラッグを出さない。
  const canDrag = canEdit && filter === "";

  const handleDragEnd = (event: DragEndEvent): void => {
    if (event.over === null || event.active.id === event.over.id) {
      return;
    }
    const fromIndex = pages.findIndex((page) => page.id === event.active.id);
    const toIndex = pages.findIndex((page) => page.id === event.over?.id);
    const order = orderAfterMove(
      pages.map((page) => page.order),
      fromIndex,
      toIndex,
    );
    const moved = arrayMove(pages, fromIndex, toIndex).map((page) => (page.id === event.active.id ? { ...page, order } : page));
    queryClient.setQueryData(PAGES_QUERY_KEY, moved);
    reorder.mutate({ id: String(event.active.id), order });
  };

  return (
    <main>
      <div className="page-header">
        <h1>{TEXT_NAV_PAGES}</h1>
        {canEdit && (
          <button type="button" className="button-primary" onClick={() => create.mutate()}>
            {TEXT_NEW_PAGE}
          </button>
        )}
      </div>
      <div className="toolbar">
        <label>
          {TEXT_FILTER_LABEL}
          <input type="search" value={filter} onChange={(e) => setFilter(e.target.value)} />
        </label>
      </div>
      {actionFailed && <p role="alert">{TEXT_ACTION_FAILED}</p>}
      <DndContext collisionDetection={closestCenter} onDragEnd={handleDragEnd}>
        <SortableContext items={visible.map((page) => page.id)} strategy={verticalListSortingStrategy}>
          <ul className="item-list">
            {visible.map((page) => (
              <PageRow
                key={page.id}
                page={page}
                canEdit={canEdit}
                canDrag={canDrag}
                confirming={confirmingId === page.id}
                onAskDelete={() => setConfirmingId(page.id)}
                onCancelDelete={() => setConfirmingId(null)}
                onDelete={() => trash.mutate(page.id)}
              />
            ))}
          </ul>
        </SortableContext>
      </DndContext>
    </main>
  );
}
