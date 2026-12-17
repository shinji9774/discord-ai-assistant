import { createContext, useContext } from "react";
import type { Me } from "../api/types";

export const MeContext = createContext<Me | null>(null);

// AuthGate の内側でだけ使う。
export function useMe(): Me {
  const me = useContext(MeContext);
  if (me === null) {
    throw new Error("AuthGate の内側で使ってください");
  }
  return me;
}

export function useCanEdit(): boolean {
  return useMe().isStaff;
}
