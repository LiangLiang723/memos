export const dataViews = ["attachments", "map", "calendar", "memories", "birthday"] as const;
export type ScopedView = (typeof dataViews)[number];
export type DataScope = "workspace" | "mine";

// Store exceptions only. Missing preferences and newly introduced views are shared.
export function scopeFor(personalViews: readonly string[] | undefined, view: ScopedView): DataScope {
  return personalViews?.includes(view) ? "mine" : "workspace";
}

export function changeScope(personalViews: readonly string[], view: ScopedView | "all", scope: DataScope) {
  return dataViews.filter((key) => (view === "all" || view === key ? scope === "mine" : personalViews.includes(key)));
}
