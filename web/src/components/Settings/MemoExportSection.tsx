import { DownloadIcon, LoaderCircleIcon } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { OptionSelect } from "@/components/ui/option-select";
import { getRequestToken } from "@/connect";
import { useListUsers } from "@/hooks/useUserQueries";
import { State } from "@/types/proto/api/v1/common_pb";
import { useTranslate } from "@/utils/i18n";
import MemoImportSection from "./MemoImportSection";
import SettingSection from "./SettingSection";

type SaveWindow = Window & {
  showSaveFilePicker?: (options: { suggestedName: string }) => Promise<FileSystemFileHandle>;
};

const saveDownload = (url: string, filename: string) => {
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  link.referrerPolicy = "no-referrer";
  document.body.appendChild(link);
  link.click();
  link.remove();
};

const MemoExportSection = () => {
  const t = useTranslate();
  const { data: users = [], isLoading, isError } = useListUsers();
  const [name, setName] = useState("");
  const accounts = users.map((user) => ({ ...user, label: (user.displayName || user.username) + " (@" + user.username + ")" }));
  const targets = accounts.filter((user) => user.state === State.NORMAL).map(({ name, label }) => ({ value: name, label }));
  const [importing, setImporting] = useState(false);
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
      const filename = `memos-${name || "workspace"}-${new Date().toISOString().slice(0, 10)}.zip`;
      // On supporting browsers, stream directly into the selected file.
      const handle = await (window as SaveWindow).showSaveFilePicker?.({ suggestedName: filename });
      const token = await getRequestToken();
      const endpoint = name ? `/file/users/${encodeURIComponent(name)}/export` : "/file/workspace/export";
      const options: RequestInit = {
        signal: abort.signal,
        credentials: "same-origin",
        cache: "no-store",
        headers: token ? { Authorization: `Bearer ${token}` } : {},
      };
      // Without a picker (including plain HTTP), hand the completed archive to
      // the native download manager. The link still requires the login cookie.
      if (!handle && token) {
        const prepared = await fetch(endpoint, { ...options, method: "POST" });
        if (prepared.ok) {
          const { id } = await prepared.json();
          abort.signal.throwIfAborted();
          if (typeof id !== "string" || !id) throw new Error(t("setting.export-section.failed"));
          saveDownload(`${endpoint}?prepared=${encodeURIComponent(id)}`, filename);
          setMessage(t("setting.export-section.started"));
          return;
        }
        // A token-only client can still fetch the archive using Authorization.
        if (prepared.status !== 412) {
          throw new Error(prepared.status === 429 ? t("setting.export-section.busy") : t("setting.export-section.failed"));
        }
      }
      const response = await fetch(endpoint, options);
      if (!response.ok || !response.body || !response.headers.get("Content-Type")?.includes("application/vnd.usememos.export+zip")) {
        throw new Error(response.status === 429 ? t("setting.export-section.busy") : t("setting.export-section.failed"));
      }
      setMessage(t("setting.export-section.saving"));
      if (handle) {
        const writable = await handle.createWritable();
        await response.body.pipeTo(writable, { signal: abort.signal });
      } else {
        const url = URL.createObjectURL(await response.blob());
        saveDownload(url, filename);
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
    <>
      <SettingSection
        title={t("setting.export")}
        description={t(name ? "setting.export-section.description" : "setting.export-section.workspace")}
      >
        <div className="flex flex-col gap-2">
          <span className="text-sm font-medium">{t("setting.export-section.scope")}</span>
          <OptionSelect
            label={t("setting.export-section.scope")}
            value={name}
            className="w-full max-w-sm"
            options={[{ value: "", label: t("scope.workspace") }, ...accounts.map(({ username, label }) => ({ value: username, label }))]}
            onChange={(v) => {
              setName(v);
              setMessage("");
              setFailed(false);
            }}
            disabled={working || isLoading || importing}
          />
        </div>
        <div className="text-sm text-muted-foreground">
          {t(name ? "setting.export-section.privacy" : "setting.export-section.workspacePrivacy")}
        </div>
        <div className="flex items-center gap-2">
          <Button onClick={download} disabled={working || importing || (!!name && !users.some((u) => u.username === name))}>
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
      <MemoImportSection accounts={targets} disabled={working || isLoading} onLock={setImporting} />
    </>
  );
};
export default MemoExportSection;
