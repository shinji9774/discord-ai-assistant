import "@blocknote/core/fonts/inter.css";
import { BlockNoteView } from "@blocknote/mantine";
import "@blocknote/mantine/style.css";
import { filterSuggestionItems } from "@blocknote/core/extensions";
import { SuggestionMenuController, getDefaultReactSlashMenuItems, useCreateBlockNote } from "@blocknote/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useRef, useState } from "react";
import { useParams } from "react-router";
import { useWorkspaceApi } from "../api/WorkspaceApiProvider";
import type { Page } from "../api/types";
import { useCanEdit } from "../auth/useMe";
import { ConflictDialog } from "./ConflictDialog";
import { isNearContentLimit } from "./contentSize";
import { readOnlyReason } from "./editMode";
import { initialBlocks } from "./editorContent";
import { editorSchema } from "./editorSchema";
import { useAutosave } from "./useAutosave";
import type { SaveState, Snapshot } from "./useAutosave";
import { TEXT_LOADING, TEXT_LOAD_ERROR, TEXT_PERMISSION_LOST } from "../text";
import "./PageEditor.css";

const TEXT_TITLE_LABEL = "タイトル";
const TEXT_NEAR_LIMIT = "残りわずかです";
const TEXT_IN_TRASH = "ゴミ箱にあります";
const TEXT_COPY_BODY = "本文をコピー";
const TEXT_INSERT_TABLE_VIEW = "表のビュー";
const SLASH_TRIGGER = "/";

const SAVE_STATE_TEXT: Record<SaveState, string> = {
  saved: "保存済み",
  dirty: "未保存の変更があります",
  saving: "保存中",
  error: "保存に失敗しました。編集を続けると再び保存します",
  conflict: "他の人の変更と衝突しました",
  forbidden: "保存できません",
  tooLarge: "本文が大きすぎて保存できません",
};

const pageQueryKey = (id: string): readonly string[] => ["page", id];

interface BodyProps {
  page: Page;
  onReloadLatest: (latest: Page) => void;
}

function PageEditorBody(props: BodyProps): React.JSX.Element {
  const { page } = props;
  const api = useWorkspaceApi();
  const canEdit = useCanEdit();
  const versionRef = useRef(page.version);
  const save = useCallback(
    async (snapshot: Snapshot): Promise<Page> => {
      const saved = await api.savePage(page.id, { ...snapshot, baseVersion: versionRef.current });
      versionRef.current = saved.version;
      return saved;
    },
    [api, page.id],
  );
  const autosave = useAutosave({ save });
  const [title, setTitle] = useState(page.title);
  const [nearLimit, setNearLimit] = useState(isNearContentLimit(page.content));
  const editor = useCreateBlockNote({ schema: editorSchema, initialContent: initialBlocks(page.content) });

  const reason = readOnlyReason({ canEdit, inTrash: page.inTrash, saveState: autosave.state });
  const copyBody = (): void => void navigator.clipboard.writeText(editor.blocksToMarkdownLossy());
  // 表のビューは、挿入後にブロックの中で表の一覧から選ぶ（5.5）。
  const slashMenuItems = async (query: string) =>
    filterSuggestionItems(
      [
        ...getDefaultReactSlashMenuItems(editor),
        {
          title: TEXT_INSERT_TABLE_VIEW,
          group: TEXT_INSERT_TABLE_VIEW,
          onItemClick: () => void editor.insertBlocks([{ type: "tableView" }], editor.getTextCursorPosition().block, "after"),
        },
      ],
      query,
    );
  const notify = (nextTitle: string): void => {
    const content = editor.document;
    setNearLimit(isNearContentLimit(content));
    autosave.change({ title: nextTitle, content });
  };

  const conflictLatest = autosave.latest;

  return (
    <div className="page-editor">
      <p role="status" className="page-editor-status">{SAVE_STATE_TEXT[autosave.state]}</p>
      {nearLimit && <p role="alert">{TEXT_NEAR_LIMIT}</p>}
      {reason === "inTrash" && <p role="alert">{TEXT_IN_TRASH}</p>}
      {reason === "forbidden" && (
        <div role="alert" className="page-editor-notice">
          <p>{TEXT_PERMISSION_LOST}</p>
          <button type="button" onClick={copyBody}>
            {TEXT_COPY_BODY}
          </button>
        </div>
      )}
      <input
        className="page-editor-title"
        aria-label={TEXT_TITLE_LABEL}
        value={title}
        readOnly={reason !== null}
        onChange={(event) => {
          setTitle(event.target.value);
          notify(event.target.value);
        }}
      />
      <BlockNoteView editor={editor} editable={reason === null} slashMenu={false} onChange={() => notify(title)}>
        <SuggestionMenuController triggerCharacter={SLASH_TRIGGER} getItems={slashMenuItems} />
      </BlockNoteView>
      {autosave.state === "conflict" && conflictLatest !== undefined && (
        <ConflictDialog latest={conflictLatest} copyMine={copyBody} onClose={() => props.onReloadLatest(conflictLatest)} />
      )}
    </div>
  );
}

// 開くたびに最新を取り直す（古い version で保存して衝突しないよう、キャッシュは残さない）。
export function PageEditor(): React.JSX.Element {
  const { id = "" } = useParams();
  const api = useWorkspaceApi();
  const queryClient = useQueryClient();
  const query = useQuery({ queryKey: pageQueryKey(id), queryFn: () => api.getPage(id), staleTime: Infinity, gcTime: 0 });

  if (query.isPending) {
    return <p>{TEXT_LOADING}</p>;
  }
  if (query.isError) {
    return <p>{TEXT_LOAD_ERROR}</p>;
  }
  // 閉じて最新を読み込むときは、キャッシュを最新に差し替え、key の変化で編集画面を作り直す。
  return (
    <PageEditorBody
      key={`${query.data.id}:${query.data.version}`}
      page={query.data}
      onReloadLatest={(latest) => queryClient.setQueryData(pageQueryKey(id), latest)}
    />
  );
}
