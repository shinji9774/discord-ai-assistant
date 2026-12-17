import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError } from "../api/types";
import type { Page } from "../api/types";
import { AUTOSAVE_DELAY_MS } from "../limits";

export type SaveState = "saved" | "dirty" | "saving" | "error" | "conflict" | "forbidden" | "tooLarge";

export interface Snapshot {
  title: string;
  content: unknown;
}

interface Args {
  save: (snapshot: Snapshot) => Promise<Page>;
  delayMs?: number;
}

interface Result {
  state: SaveState;
  change(snapshot: Snapshot): void;
  latest?: Page; // 直前の保存の応答。conflict のときは、衝突した相手の最新のページ
}

function failureState(error: unknown): SaveState {
  if (!(error instanceof ApiError)) {
    return "error";
  }
  switch (error.body.code) {
    case "conflict":
      return "conflict";
    case "forbidden":
    case "not_member": // 保存の途中でサーバの参加者でなくなった場合。権限を失ったのと同じに扱う
      return "forbidden";
    case "too_large":
      return "tooLarge";
    default:
      return "error";
  }
}

// 最後の change から delayMs 後に保存する。保存中の change は、完了後にもう一度保存する。
// conflict と forbidden になったら、以後は保存しない。
export function useAutosave(args: Args): Result {
  const { save, delayMs = AUTOSAVE_DELAY_MS } = args;
  const [state, setState] = useState<SaveState>("saved");
  const [latest, setLatest] = useState<Page | undefined>(undefined);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const pending = useRef<Snapshot | null>(null);
  const saving = useRef(false);
  const stopped = useRef(false);
  const mounted = useRef(true);
  const saveRef = useRef(save);
  saveRef.current = save;

  // アンマウント後は、保存は続けても state を更新しない。
  const setStateIfMounted = useCallback((next: SaveState): void => {
    if (mounted.current) {
      setState(next);
    }
  }, []);

  const flush = useCallback(async (): Promise<void> => {
    const snapshot = pending.current;
    if (snapshot === null || saving.current || stopped.current) {
      return;
    }
    pending.current = null;
    saving.current = true;
    setStateIfMounted("saving");
    try {
      const saved = await saveRef.current(snapshot);
      if (mounted.current) {
        setLatest(saved);
      }
      saving.current = false;
      if (pending.current === null) {
        setStateIfMounted("saved");
        return;
      }
      await flush();
    } catch (error) {
      saving.current = false;
      pending.current = null;
      const failed = failureState(error);
      stopped.current = failed === "conflict" || failed === "forbidden";
      if (failed === "conflict" && error instanceof ApiError && mounted.current) {
        setLatest(error.body.latest);
      }
      setStateIfMounted(failed);
    }
  }, [setStateIfMounted]);

  const change = useCallback(
    (snapshot: Snapshot): void => {
      if (stopped.current) {
        return;
      }
      pending.current = snapshot;
      if (saving.current) {
        return;
      }
      setState("dirty");
      clearTimeout(timer.current);
      timer.current = setTimeout(() => void flush(), delayMs);
    },
    [delayMs, flush],
  );

  // 画面を離れるときは、待っている変更をすぐ保存する（保存中なら、完了後に続けて保存される）。
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      clearTimeout(timer.current);
      void flush();
    };
  }, [flush]);

  // タブを閉じる・再読み込みするときは、未保存の変更がある間だけ警告する。
  useEffect(() => {
    if (state !== "dirty" && state !== "saving") {
      return;
    }
    const warn = (event: BeforeUnloadEvent): void => {
      event.preventDefault();
      event.returnValue = "";
    };
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [state]);

  return { state, change, latest };
}
