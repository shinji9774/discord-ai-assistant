import { useTableList } from "../tables/tableList";
import { TableViews } from "../tables/TableViews";
import { TEXT_LOADING, TEXT_LOAD_ERROR } from "../text";

const TEXT_PICK_TABLE_LABEL = "表を選ぶ";
const TEXT_PICK_TABLE_PLACEHOLDER = "表を選んでください";

function TablePicker(props: { onSelectTable: (tableId: string) => void }): React.JSX.Element {
  const tables = useTableList();
  if (tables.isPending) return <p>{TEXT_LOADING}</p>;
  if (tables.isError) return <p>{TEXT_LOAD_ERROR}</p>;
  return (
    <select aria-label={TEXT_PICK_TABLE_LABEL} value="" onChange={(event) => props.onSelectTable(event.target.value)}>
      <option value="">{TEXT_PICK_TABLE_PLACEHOLDER}</option>
      {tables.data.map((t) => (
        <option key={t.id} value={t.id}>
          {t.name}
        </option>
      ))}
    </select>
  );
}

// ページ本文に置く表のビュー。表がまだ選ばれていなければ、表の一覧から選ばせる（5.5）。
// 閲覧専用のページでも表を出す。表がゴミ箱にあるか存在しなければ何も描画しない（5.8）。
export function TableViewBlock(props: { tableId: string; onSelectTable?: (tableId: string) => void }): React.JSX.Element | null {
  if (props.tableId === "") return props.onSelectTable === undefined ? null : <TablePicker onSelectTable={props.onSelectTable} />;
  return <TableViews tableId={props.tableId} embedded />;
}
