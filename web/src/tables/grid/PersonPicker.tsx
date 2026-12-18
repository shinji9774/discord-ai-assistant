import { useDebouncedValue } from "@mantine/hooks";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useWorkspaceApi } from "../../api/WorkspaceApiProvider";
import type { Person } from "../../api/types";
import { MEMBER_SEARCH_DEBOUNCE_MS } from "../../limits";

const TEXT_SEARCH_LABEL = "参加者を名前で検索";
const TEXT_SEARCH_FAILED = "検索に失敗しました";
const TEXT_REMOVE = "外す";
const TEXT_SUBMIT = "決定";
const TEXT_CANCEL = "キャンセル";

interface Props {
  value: Person[];
  onSubmit: (people: Person[]) => void;
  onCancel: () => void;
}

// Discord サーバの参加者を名前で検索して選ぶ（4.5）。入力が止まってから検索する。
export function PersonPicker(props: Props): React.JSX.Element {
  const api = useWorkspaceApi();
  const [selected, setSelected] = useState<Person[]>(props.value);
  const [input, setInput] = useState("");
  const [keyword] = useDebouncedValue(input, MEMBER_SEARCH_DEBOUNCE_MS);
  const search = useQuery({ queryKey: ["members", keyword], queryFn: () => api.searchMembers(keyword) });
  const candidates = (search.data ?? []).filter((m) => !selected.some((s) => s.id === m.id));

  return (
    <div role="dialog" className="dialog" aria-label={TEXT_SEARCH_LABEL}>
      <ul>
        {selected.map((p) => (
          <li key={p.id}>
            {p.name}
            <button type="button" onClick={() => setSelected(selected.filter((s) => s.id !== p.id))}>
              {TEXT_REMOVE}
            </button>
          </li>
        ))}
      </ul>
      <input aria-label={TEXT_SEARCH_LABEL} value={input} onChange={(event) => setInput(event.target.value)} />
      {search.isError && <p role="alert">{TEXT_SEARCH_FAILED}</p>}
      <ul>
        {candidates.map((m) => (
          <li key={m.id}>
            <button type="button" onClick={() => setSelected([...selected, { id: m.id, name: m.name }])}>
              {m.name}
            </button>
          </li>
        ))}
      </ul>
      <button type="button" onClick={() => props.onSubmit(selected)}>
        {TEXT_SUBMIT}
      </button>
      <button type="button" onClick={props.onCancel}>
        {TEXT_CANCEL}
      </button>
    </div>
  );
}
