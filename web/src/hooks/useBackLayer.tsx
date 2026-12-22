import { createContext, type ReactNode, useCallback, useContext, useEffect, useLayoutEffect, useRef } from "react";
import { type BlockerFunction, useBlocker } from "react-router-dom";

type Close = () => void;
const Layers = createContext<((close: Close) => () => void) | null>(null);

// Use a single router blocker. Opening a dialog must not add a duplicate
// page to history, and following a link inside a drawer must still navigate.
export function BackLayerProvider({ children }: { children: ReactNode }) {
  const stack = useRef(new Set<Close>());
  const register = useCallback((close: Close) => {
    stack.current.add(close);
    return () => stack.current.delete(close);
  }, []);
  const blocker = useBlocker(useCallback<BlockerFunction>(({ historyAction }) => historyAction === "POP" && stack.current.size > 0, []));
  useEffect(() => {
    if (blocker.state !== "blocked") return;
    blocker.reset();
    Array.from(stack.current).at(-1)?.();
  }, [blocker]);

  return <Layers.Provider value={register}>{children}</Layers.Provider>;
}

// Updating a callback must not bring an older dialog in front of its children.
export function useBackLayer(open: boolean, close: Close) {
  const register = useContext(Layers);
  const latest = useRef(close);
  useLayoutEffect(() => {
    latest.current = close;
  });
  useLayoutEffect(() => {
    if (open && register) return register(() => latest.current());
  }, [register, open]);
}
