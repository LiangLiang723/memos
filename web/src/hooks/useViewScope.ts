import { useAuth } from "@/contexts/AuthContext";
import { type ScopedView, scopeFor } from "@/lib/view-scope";

export function useViewScope(view: ScopedView) {
  const { userGeneralSetting } = useAuth();
  return scopeFor(userGeneralSetting?.personalViews, view);
}
