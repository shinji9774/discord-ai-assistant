import { BlockNoteSchema, defaultBlockSpecs } from "@blocknote/core";
import { createReactBlockSpec } from "@blocknote/react";
import { createElement } from "react";
import { TableViewBlock } from "./TableViewBlock";

const BLOCK_TYPE_TABLE_VIEW = "tableView";

// 表は、ページから独立したデータとして持ち、tableView で参照する。
const tableViewBlock = createReactBlockSpec(
  {
    type: BLOCK_TYPE_TABLE_VIEW,
    propSchema: { tableId: { default: "" } },
    content: "none",
  },
  {
    render: ({ block, editor }) =>
      createElement(TableViewBlock, {
        tableId: block.props.tableId,
        onSelectTable: editor.isEditable ? (tableId: string) => editor.updateBlock(block, { props: { tableId } }) : undefined,
      }),
  },
);

// 既定のブロックから、画像・動画・音声・ファイルと組み込みの表を除き、表のビュー（tableView）を加える。
const { image, video, audio, file, table, ...allowedBlockSpecs } = defaultBlockSpecs;
void [image, video, audio, file, table];

export const editorSchema = BlockNoteSchema.create({
  blockSpecs: { ...allowedBlockSpecs, tableView: tableViewBlock() },
});
