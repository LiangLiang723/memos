import { PauseIcon, PlayIcon, RotateCwIcon } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Progress } from "@/components/ui/progress";
import { useTranslate } from "@/utils/i18n";
import { uploadService } from "../services/uploadService";
import { useEditorContext } from "../state";
import type { LocalFile } from "../types/attachment";

// Only the head of the queue runs. A successfully committed file becomes an
// attachment immediately, even if a later file fails or more files are added.
export function UploadQueue({ owner }: { owner: string }) {
  const t = useTranslate();
  const { state, actions, dispatch } = useEditorContext();
  const files = state.localFiles;
  const active = files[0];
  const [blocked, setBlocked] = useState<{ item: LocalFile; reason: "paused" | "failed"; message?: string }>();
  const stopped = blocked?.item === active ? blocked : undefined;
  const previous = useRef<LocalFile[]>([]);
  const finished = useRef(0);
  const remaining = useRef(0);

  useEffect(() => {
    return () => {
      // Keep resumable sessions alive when navigating away, but release local previews.
      for (const item of previous.current) URL.revokeObjectURL(item.previewUrl);
    };
  }, []);

  useEffect(() => {
    setBlocked((item) => (item?.item === files[0] ? item : undefined));
    for (const old of previous.current) {
      if (!files.includes(old)) {
        uploadService.cancel(old);
        URL.revokeObjectURL(old.previewUrl);
      }
    }
    previous.current = files;
    remaining.current = files.reduce((n, f) => n + f.file.size, 0);
    if (!files.length) {
      finished.current = 0;
      dispatch(actions.setUploadProgress(0));
    }
  }, [files, actions, dispatch]);

  useEffect(() => {
    dispatch(actions.setLoading("uploading", Boolean(active && !stopped)));
    if (!active || !owner || stopped) return;
    const controller = new AbortController();
    const { signal } = controller;
    const progress = (bytes: number) => {
      if (!signal.aborted)
        dispatch(
          actions.setUploadProgress(Math.floor(((finished.current + bytes) * 100) / Math.max(1, finished.current + remaining.current))),
        );
    };
    void uploadService
      .uploadFile(active, owner, signal, progress)
      .then((attachment) => {
        if (signal.aborted) return;
        finished.current += active.file.size;
        dispatch(actions.addAttachment(attachment));
        dispatch(actions.removeLocalFile(active.previewUrl));
      })
      .catch((error: unknown) => {
        if (!signal.aborted) setBlocked({ item: active, reason: "failed", message: error instanceof Error ? error.message : undefined });
      });
    return () => controller.abort();
  }, [active, owner, stopped, actions, dispatch]);

  if (!active) return null;
  const failed = stopped?.reason === "failed";
  return (
    <div className="flex flex-col gap-1 rounded-lg bg-muted/50 px-3 py-2">
      <div className="flex items-center gap-2 text-sm">
        <span className="min-w-0 flex-1 truncate" title={active.file.name}>
          {active.file.name}
        </span>
        <span className="shrink-0 text-muted-foreground tabular-nums">{state.ui.uploadProgress}%</span>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          className="h-7 shrink-0 px-2"
          onClick={() => setBlocked(stopped ? undefined : { item: active, reason: "paused" })}
        >
          {failed ? <RotateCwIcon className="size-4" /> : stopped ? <PlayIcon className="size-4" /> : <PauseIcon className="size-4" />}
          {failed ? t("editor.upload-retry") : stopped ? t("editor.upload-resume") : t("editor.upload-pause")}
        </Button>
      </div>
      <Progress aria-label={active.file.name} value={state.ui.uploadProgress} max={100} />
      {failed && (
        <span role="alert" className="text-sm break-words text-destructive">
          {t("editor.upload-failed")} {stopped.message}
        </span>
      )}
    </div>
  );
}
