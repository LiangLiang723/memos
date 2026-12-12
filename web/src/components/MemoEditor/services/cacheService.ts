export const CACHE_DEBOUNCE_DELAY = 500;

// Storage may be blocked or full. Keep edits available while this tab is open,
// without letting a storage error turn an already committed save into a retry.
const memoryDrafts = new Map<string, string>();
const pending = new Map<string, { timer: number; content: string }>();

function cancel(key: string) {
  const entry = pending.get(key);
  if (entry) {
    window.clearTimeout(entry.timer);
    pending.delete(key);
  }
}

function flush(key: string) {
  const entry = pending.get(key);
  if (!entry) return;
  cancel(key);
  persist(key, entry.content.trim() ? entry.content : "");
}

function persist(key: string, content: string) {
  try {
    if (content) localStorage.setItem(key, content);
    else localStorage.removeItem(key);
    memoryDrafts.delete(key);
  } catch {
    memoryDrafts.set(key, content);
  }
}

export const cacheService = {
  key: (username: string, cacheKey?: string): string => `${username}-${cacheKey || ""}`,
  save(key: string, content: string) {
    cancel(key);
    const timer = window.setTimeout(() => flush(key), CACHE_DEBOUNCE_DELAY);
    pending.set(key, { timer, content });
  },
  flush,
  load(key: string): string {
    const draft = pending.get(key)?.content ?? memoryDrafts.get(key);
    if (draft !== undefined) return draft;
    try {
      return localStorage.getItem(key) ?? "";
    } catch {
      return "";
    }
  },
  clear(key: string) {
    cancel(key);
    persist(key, "");
  },
};
