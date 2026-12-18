import { BlockNoteView } from "@blocknote/mantine";
import { useCreateBlockNote } from "@blocknote/react";
import type { Page } from "../api/types";
import { initialBlocks } from "./editorContent";
import { editorSchema } from "./editorSchema";

const TEXT_CONFLICT_TITLE = "他の人の変更と衝突しました";
const TEXT_CONFLICT_GUIDE = "あなたの変更は保存されていません。最新の内容を確かめ、必要なら自分の本文をコピーしてください。";
const TEXT_LATEST_HEADING = "最新の内容";
const TEXT_COPY_MINE = "自分の本文をコピー";
const TEXT_CLOSE = "閉じて最新を読み込む";

interface Props {
  latest: Page;
  copyMine: () => void; // 自分の本文を Markdown にしてクリップボードへ入れる
  onClose: () => void;
}

export function ConflictDialog(props: Props): React.JSX.Element {
  const editor = useCreateBlockNote({ schema: editorSchema, initialContent: initialBlocks(props.latest.content) });
  return (
    <div role="dialog" className="dialog" aria-label={TEXT_CONFLICT_TITLE}>
      <h2>{TEXT_CONFLICT_TITLE}</h2>
      <p>{TEXT_CONFLICT_GUIDE}</p>
      <button type="button" onClick={props.copyMine}>
        {TEXT_COPY_MINE}
      </button>
      <h3>{TEXT_LATEST_HEADING}</h3>
      <p>{props.latest.title}</p>
      <BlockNoteView editor={editor} editable={false} />
      <button type="button" className="button-primary" onClick={props.onClose}>
        {TEXT_CLOSE}
      </button>
    </div>
  );
}
