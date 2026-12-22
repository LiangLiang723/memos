import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import copy from "copy-to-clipboard";
import { LinkIcon, LoaderCircleIcon } from "lucide-react";
import { useState } from "react";
import toast from "react-hot-toast";
import { Button } from "@/components/ui/button";
import { DatePicker } from "@/components/ui/date-picker";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { diaryServiceClient } from "@/connect";
import useCurrentUser from "@/hooks/useCurrentUser";
import { useViewScope } from "@/hooks/useViewScope";
import { workspaceBirthdayPath } from "@/router/routes";
import { User_Role } from "@/types/proto/api/v1/user_service_pb";
import { useTranslate } from "@/utils/i18n";
import { localDate, validDate } from "./model";

function readLocal(key: string) {
  try {
    const date = localStorage.getItem(key) ?? "";
    return validDate(date) ? date : "";
  } catch {
    return "";
  }
}

export function useBirthday(storageID: string, sharedLink: boolean) {
  const user = useCurrentUser();
  const shared = useViewScope("birthday") === "workspace";
  const key = "memos.birthday." + storageID;
  const [personal, setPersonal] = useState(() => readLocal(key));
  const [temporary, setTemporary] = useState(false);
  const cache = useQueryClient();
  const queryKey = ["diary-settings", storageID];
  const query = useQuery({
    queryKey,
    enabled: !!user && (shared || sharedLink),
    queryFn: ({ signal }) => diaryServiceClient.getDiarySettings({}, { signal }),
    staleTime: 0,
    refetchOnWindowFocus: "always",
  });
  const mutation = useMutation({
    mutationFn: (birthday: string) => diaryServiceClient.updateDiarySettings({ birthday }),
    onSuccess: async (setting) => {
      await cache.cancelQueries({ queryKey });
      cache.setQueryData(queryKey, setting);
    },
  });
  const save = async (value: string) => {
    if (shared || sharedLink) {
      await mutation.mutateAsync(value);
      return;
    }
    setPersonal(value);
    try {
      if (value) localStorage.setItem(key, value);
      else localStorage.removeItem(key);
      setTemporary(false);
    } catch {
      setTemporary(true);
    }
  };
  const workspace = query.data?.birthday ?? "";
  return {
    birthday: shared || sharedLink ? workspace : personal,
    shared: shared || sharedLink,
    workspace,
    personal,
    temporary,
    query,
    mutation,
    save,
    canEdit: (!shared && !sharedLink) || user?.role === User_Role.ADMIN,
  };
}

export function BirthdayDialog({ settings, close }: { settings: ReturnType<typeof useBirthday>; close: () => void }) {
  const t = useTranslate();
  const { personal, workspace, shared, canEdit, mutation, query } = settings;
  const current = shared ? workspace : personal;
  const [draft, setDraft] = useState<string>();
  const next = draft ?? current;
  const now = localDate(new Date());
  const submit = async (value: string) => {
    try {
      await settings.save(value);
      close();
    } catch {
      toast.error(t("diary.actionFailed"));
    }
  };
  const share = () => {
    const url = new URL(workspaceBirthdayPath, window.location.origin);
    if (copy(url.toString())) toast.success(t("message.copied"));
    else toast.error(t("diary.actionFailed"));
  };
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !mutation.isPending) close();
      }}
    >
      <DialogContent showCloseButton={!mutation.isPending}>
        <DialogHeader>
          <DialogTitle>{t(shared ? "scope.sharedBirthday" : "memory.birthday")}</DialogTitle>
          <DialogDescription>{t(shared ? "scope.birthdayHint" : "memory.privacy")}</DialogDescription>
        </DialogHeader>
        {shared && query.isLoading ? (
          <LoaderCircleIcon className="animate-spin" />
        ) : shared && query.isError ? (
          <Button variant="outline" onClick={() => query.refetch()}>
            {t("calendarView.retry")}
          </Button>
        ) : (
          <>
            {canEdit ? (
              <DatePicker label={t("memory.chooseDate")} value={next} max={now} onChange={setDraft} disabled={mutation.isPending} />
            ) : (
              <p className="text-lg font-semibold tabular-nums">{current || t("scope.unset")}</p>
            )}
            {shared && canEdit && personal && !workspace && personal !== next && (
              <Button variant="secondary" size="sm" onClick={() => setDraft(personal)}>
                {t("scope.useLocal", { date: personal })}
              </Button>
            )}
            <DialogFooter className="flex-wrap">
              {shared && workspace && (
                <Button variant="outline" onClick={share}>
                  <LinkIcon />
                  {t("scope.share")}
                </Button>
              )}
              {canEdit && current && (
                <Button variant="ghost" disabled={mutation.isPending} onClick={() => submit("")}>
                  {t("memory.clearBirthday")}
                </Button>
              )}
              {canEdit && (
                <Button disabled={mutation.isPending || !validDate(next) || next > now || next === current} onClick={() => submit(next)}>
                  {t("common.save")}
                </Button>
              )}
            </DialogFooter>
          </>
        )}
      </DialogContent>
    </Dialog>
  );
}
