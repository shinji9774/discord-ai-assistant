import { useState } from "react";
import type { Column, ColumnType } from "../../api/types";

const TEXT_NAME_LABEL = "列の名前";
const TEXT_TYPE_LABEL = "列の型";
const TEXT_SAVE = "保存";
const TEXT_ADD = "追加";
const TEXT_DELETE = "列を削除";
const TEXT_CANCEL = "閉じる";

const COLUMN_TYPE_LABELS: Record<ColumnType, string> = {
  text: "テキスト",
  select: "単一選択",
  multiSelect: "複数選択",
  date: "日付",
  person: "人",
  link: "リンク",
};
const COLUMN_TYPES = Object.keys(COLUMN_TYPE_LABELS) as ColumnType[];

interface Props {
  column: Column | null; // null なら新しい列を追加する
  onSubmit: (input: { name: string; type: ColumnType }) => void;
  onDelete: () => void;
  onClose: () => void;
}

export function ColumnMenu(props: Props): React.JSX.Element {
  const { column } = props;
  const [name, setName] = useState(column?.name ?? "");
  const [type, setType] = useState<ColumnType>(column?.type ?? "text");

  return (
    <div role="dialog" className="dialog" aria-label={column === null ? TEXT_ADD : column.name}>
      <input aria-label={TEXT_NAME_LABEL} value={name} onChange={(event) => setName(event.target.value)} />
      <select aria-label={TEXT_TYPE_LABEL} value={type} onChange={(event) => setType(event.target.value as ColumnType)}>
        {COLUMN_TYPES.map((t) => (
          <option key={t} value={t}>
            {COLUMN_TYPE_LABELS[t]}
          </option>
        ))}
      </select>
      <button type="button" disabled={name.trim() === ""} onClick={() => props.onSubmit({ name: name.trim(), type })}>
        {column === null ? TEXT_ADD : TEXT_SAVE}
      </button>
      {column !== null && (
        <button type="button" onClick={props.onDelete}>
          {TEXT_DELETE}
        </button>
      )}
      <button type="button" onClick={props.onClose}>
        {TEXT_CANCEL}
      </button>
    </div>
  );
}
