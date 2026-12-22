import { Code, ConnectError } from "@connectrpc/connect";
import { useQueryClient } from "@tanstack/react-query";
import { ArchiveRestoreIcon, CheckIcon, FileArchiveIcon, LoaderCircleIcon, UploadIcon } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { FileInput } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { OptionSelect } from "@/components/ui/option-select";
import { Progress } from "@/components/ui/progress";
import { diaryServiceClient } from "@/connect";
import { memoKeys } from "@/hooks/useMemoQueries";
import { userKeys } from "@/hooks/useUserQueries";
import { ImportMemoArchiveRequest_Action as Action, type ImportMemoArchiveResponse } from "@/types/proto/api/v1/diary_service_pb";
import { formatFileSize } from "@/utils/format";
import { useTranslate } from "@/utils/i18n";
import SettingSection from "./SettingSection";

type Props = { accounts: { value: string; label: string }[]; disabled: boolean; onLock: (locked: boolean) => void };
const release = (uploadId: string) => {
  if (uploadId) void diaryServiceClient.importMemoArchive({ action: Action.CANCEL, uploadId }, { timeoutMs: 10000 }).catch(() => {});
};

export default function MemoImportSection({ accounts, disabled, onLock }: Props) {
  const t = useTranslate();
  const cache = useQueryClient();
  const [target, setTarget] = useState("");
  const [summary, setSummary] = useState<ImportMemoArchiveResponse>();
  const [keep, setKeep] = useState(false);
  const [percent, setPercent] = useState(0);
  const [step, setStep] = useState<"idle" | "upload" | "check" | "commit">("idle");
  const [failure, setFailure] = useState("");
  const [fileName, setFileName] = useState("");
  const input = useRef<HTMLInputElement>(null);
  const controller = useRef<AbortController>();
  const session = useRef("");
  const busy = step !== "idle";

  useEffect(
    () => () => {
      controller.current?.abort();
      release(session.current);
    },
    [],
  );
  const reset = () => {
    controller.current?.abort();
    release(session.current);
    controller.current = undefined;
    session.current = "";
    setSummary(undefined);
    setFailure("");
    setKeep(false);
    setStep("idle");
    setFileName("");
    setPercent(0);
    onLock(false);
  };
  const errorText = (error: unknown) => {
    if (error instanceof ConnectError) {
      if (error.code === Code.ResourceExhausted) return t("restore.noSpace");
      if (error.code === Code.NotFound) return t("restore.expired");
      if (error.rawMessage === "archive account mismatch") return t("restore.accountMismatch");
      if (error.code === Code.FailedPrecondition) return t("restore.conflict");
      if (error.code === Code.InvalidArgument) return t("restore.invalid");
    }
    return t("diary.actionFailed");
  };
  const preview = async (file: File) => {
    if (disabled || busy || !target) return;
    reset();
    if (!file.size || file.size > 16 * 1024 ** 3) {
      setFailure(t("restore.invalid"));
      return;
    }
    const abort = new AbortController();
    controller.current = abort;
    const options = { signal: abort.signal, timeoutMs: 120000 };
    onLock(true);
    setFileName(file.name);
    setStep("upload");
    try {
      const start = await diaryServiceClient.importMemoArchive({ action: Action.OPEN, totalSize: BigInt(file.size), target }, options);
      if (abort.signal.aborted) {
        release(start.uploadId);
        return;
      }
      const uploadId = start.uploadId;
      session.current = uploadId;
      if (!uploadId || start.maxChunkSize <= 0) throw new Error("Invalid upload session");
      for (let offset = 0; offset < file.size; ) {
        const end = Math.min(offset + start.maxChunkSize, file.size);
        const data = new Uint8Array(await file.slice(offset, end).arrayBuffer());
        const write = () =>
          diaryServiceClient.importMemoArchive({ action: Action.WRITE, uploadId, data, writeOffset: BigInt(offset) }, options);
        const reply = await write().catch((err: unknown) => {
          if (
            err instanceof ConnectError &&
            [Code.Unavailable, Code.DeadlineExceeded, Code.Unknown].includes(err.code) &&
            !abort.signal.aborted
          )
            return write();
          throw err;
        });
        abort.signal.throwIfAborted();
        if (reply.committedSize !== BigInt(end)) throw new Error("Incomplete chunk");
        offset = end;
        setPercent(Math.floor((100 * offset) / file.size));
      }
      setStep("check");
      const review = await diaryServiceClient.importMemoArchive(
        { action: Action.PREVIEW, uploadId },
        { signal: abort.signal, timeoutMs: 900000 },
      );
      if (!abort.signal.aborted) setSummary(review);
    } catch (error) {
      if (!abort.signal.aborted) {
        reset();
        setFailure(errorText(error));
      }
    } finally {
      if (!abort.signal.aborted) setStep("idle");
    }
  };
  const commit = async () => {
    if (!summary || busy || !session.current || summary.committed) return;
    const abort = new AbortController();
    controller.current = abort;
    setFailure("");
    setStep("commit");
    try {
      const result = await diaryServiceClient.importMemoArchive(
        {
          action: Action.COMMIT,
          uploadId: session.current,
          keepVisibility: keep,
        },
        { signal: abort.signal, timeoutMs: 900000 },
      );
      if (!result.committed) throw new Error("Import not confirmed");
      session.current = "";
      setSummary(result);
      onLock(false);
      for (const queryKey of [memoKeys.all, userKeys.stats(), ["storage-usage"], ["attachments"]])
        void cache.invalidateQueries({ queryKey });
    } catch (error) {
      if (!abort.signal.aborted) setFailure(errorText(error));
    } finally {
      if (!abort.signal.aborted) setStep("idle");
    }
  };

  return (
    <SettingSection className="border-t pt-5" title={t("restore.title")} description={t("restore.description")}>
      <div className="flex flex-col gap-2">
        <span className="text-sm font-medium">{t("restore.target")}</span>
        <OptionSelect
          label={t("restore.target")}
          value={target}
          className="w-full max-w-sm"
          options={[{ value: "", label: t("setting.export-section.account") }, ...accounts]}
          disabled={disabled || busy || (!!summary && !summary.committed)}
          onChange={(value) => {
            reset();
            setTarget(value);
          }}
        />
      </div>
      <FileInput
        accept=".zip,application/zip"
        ref={input}
        onChange={(event) => {
          const file = event.currentTarget.files?.[0];
          event.currentTarget.value = "";
          if (file) void preview(file);
        }}
      />
      {fileName && (
        <div className="flex items-center gap-2 text-sm">
          <FileArchiveIcon className="size-4 shrink-0" />
          <span className="truncate">{fileName}</span>
        </div>
      )}
      {busy && (
        <div className="space-y-2 text-sm" role="status">
          <span className="flex items-center gap-2">
            <LoaderCircleIcon className="size-4 animate-spin" />
            {step === "upload" ? t("restore.progress", { percent }) : t(step === "check" ? "restore.verifying" : "restore.writing")}
          </span>
          {step === "upload" && <Progress aria-label={t("restore.title")} value={percent} max={100} />}
        </div>
      )}
      {summary && (
        <div className="space-y-3 rounded-xl border bg-muted/30 p-4 text-sm">
          <strong className="flex items-center gap-2">
            {summary.committed ? <CheckIcon className="size-4 text-primary" /> : <ArchiveRestoreIcon className="size-4" />}
            {t(summary.committed ? "restore.success" : "restore.preview", { account: summary.account })}
          </strong>
          <p>
            {t("restore.counts", {
              count: summary.memos,
              comments: summary.comments,
              files: summary.attachments,
              size: formatFileSize(Number(summary.attachmentBytes)),
            })}
          </p>
          <p className="text-muted-foreground">{t("restore.skipped", { count: summary.skipped })}</p>
          {summary.missingParents > 0 && <p>{t("restore.orphans", { count: summary.missingParents })}</p>}
          {summary.warnings > 0 && <p>{t("restore.warnings", { count: summary.warnings })}</p>}
          {!summary.committed && summary.nonPrivate > 0 && (
            <Label className="flex items-start gap-2">
              <Checkbox className="mt-0.5" checked={keep} disabled={busy} onCheckedChange={(checked) => setKeep(checked === true)} />
              <span>{t("restore.visibility", { count: summary.nonPrivate })}</span>
            </Label>
          )}
        </div>
      )}
      {failure && (
        <p role="alert" className="text-sm text-destructive">
          {failure}
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        {(!summary || summary.committed) && !busy && (
          <Button variant="outline" disabled={disabled || !target} onClick={() => input.current?.click()}>
            <UploadIcon className="size-4" />
            {t("restore.choose")}
          </Button>
        )}
        {summary && !summary.committed && summary.memos > 0 && (
          <Button onClick={commit} disabled={busy || disabled}>
            {t("restore.confirm")}
          </Button>
        )}
        {(busy || (summary && !summary.committed)) && (
          <Button variant="ghost" disabled={step === "commit"} onClick={reset}>
            {t("common.cancel")}
          </Button>
        )}
      </div>
    </SettingSection>
  );
}
