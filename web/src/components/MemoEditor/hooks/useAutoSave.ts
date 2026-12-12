import { useEffect } from "react";
import { cacheService } from "../services";

export const useAutoSave = (content: string, username: string, cacheKey: string | undefined, enabled: boolean, savedContent?: string) => {
  useEffect(() => {
    if (!enabled) return;

    const key = cacheService.key(username, cacheKey);
    cacheService.save(key, content === savedContent ? "" : content);
  }, [content, username, cacheKey, enabled, savedContent]);

  useEffect(() => {
    if (!enabled) return;

    const key = cacheService.key(username, cacheKey);
    const flushDraft = () => {
      // Never restore a submitted draft on unmount.
      cacheService.flush(key);
    };
    const handleVisibilityChange = () => {
      if (document.visibilityState === "hidden") {
        flushDraft();
      }
    };

    window.addEventListener("pagehide", flushDraft);
    document.addEventListener("visibilitychange", handleVisibilityChange);

    return () => {
      // Flush on unmount (e.g. editor closes) to ensure the draft is persisted
      // before the component is torn down — distinct from the visibility flush above.
      flushDraft();
      window.removeEventListener("pagehide", flushDraft);
      document.removeEventListener("visibilitychange", handleVisibilityChange);
    };
  }, [username, cacheKey, enabled]);
};
