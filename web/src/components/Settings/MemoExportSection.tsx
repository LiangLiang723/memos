import { DownloadIcon, LoaderCircleIcon } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { getRequestToken } from "@/connect";
import useCurrentUser from "@/hooks/useCurrentUser";
import { useListUsers } from "@/hooks/useUserQueries";
import { useTranslate } from "@/utils/i18n";
import SettingSection from "./SettingSection";

type SaveWindow = Window & {
  showSaveFilePicker?: (options: { suggestedName: string }) => Promise<FileSystemFileHandle>;
};

const MemoExportSection = () => {
  const t = useTranslate();
  const current = useCurrentUser();
  const { data: users = [], isLoading, isError } = useListUsers();
  const [name, setName] = useState(current?.username || "");
  const [working, setWorking] = useState(false);
  const [message, setMessage] = useState("");
  const [failed, setFailed] = useState(false);
  const controller = useRef<AbortController>();
  useEffect(() => () => controller.current?.abort(), []);

  async function download() {
    const abort = new AbortController();
    controller.current = abort;
    setWorking(true);
    setFailed(false);
    setMessage(t("setting.export-section.preparing"));
    try {
      const filename = `memos-${name}-${new Date().toISOString().slice(0, 10)}.zip`;
      // On supporting browsers, stream directly into the selected file.
      const handle = await (window as SaveWindow).showSaveFilePicker?.({ suggestedName: filename });
      const token = await getRequestToken();
      const response = await fetch(`/file/users/${encodeURIComponent(name)}/export`, {
        signal: abort.signal,
        credentials: "same-origin",
        cache: "no-store",
        headers: token ? { Authorization: `Bearer ${token}` } : {},
      });
      if (!response.ok || !response.body || !response.headers.get("Content-Type")?.includes("application/vnd.usememos.export+zip")) {
        throw new Error(response.status === 429 ? t("setting.export-section.busy") : t("setting.export-section.failed"));
      }
      setMessage(t("setting.export-section.saving"));
      if (handle) {
        const writable = await handle.createWritable();
        await response.body.pipeTo(writable, { signal: abort.signal });
      } else {
        const url = URL.createObjectURL(await response.blob());
        const link = document.createElement("a");
        link.href = url;
        link.download = filename;
        document.body.appendChild(link);
        link.click();
        link.remove();
        window.setTimeout(() => URL.revokeObjectURL(url), 60_000);
      }
      setMessage(t("setting.export-section.done"));
    } catch (error) {
      if (abort.signal.aborted || (error instanceof DOMException && error.name === "AbortError")) {
        setMessage("");
      } else {
        setFailed(true);
        setMessage(error instanceof Error ? error.message : t("setting.export-section.failed"));
      }
    } finally {
      setWorking(false);
      controller.current = undefined;
    }
  }
  return (
    <SettingSection title={t("setting.export")} description={t("setting.export-section.description")}>
      <div className="flex flex-col gap-2">
        <span className="text-sm font-medium">{t("setting.export-section.account")}</span>
        <Select
          value={name}
          onValueChange={(v) => {
            setName(v);
            setMessage("");
          }}
          disabled={working || isLoading}
        >
          <SelectTrigger className="w-full max-w-sm" aria-label={t("setting.export-section.account")}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {users.map((user) => (
              <SelectItem key={user.name} value={user.username}>
                {user.displayName || user.username} (@{user.username})
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <div className="text-sm text-muted-foreground">{t("setting.export-section.privacy")}</div>
      <div className="flex items-center gap-2">
        <Button onClick={download} disabled={working || !users.some((u) => u.username === name)}>
          {working ? <LoaderCircleIcon className="size-4 animate-spin" /> : <DownloadIcon className="size-4" />}
          {t("setting.export-section.download")}
        </Button>
        {working && (
          <Button variant="ghost" onClick={() => controller.current?.abort()}>
            {t("common.cancel")}
          </Button>
        )}
      </div>
      <div role="status" className={failed || isError ? "text-sm text-destructive" : "text-sm text-muted-foreground"}>
        {isError ? t("setting.export-section.failed") : message}
      </div>
    </SettingSection>
  );
};
export default MemoExportSection;
