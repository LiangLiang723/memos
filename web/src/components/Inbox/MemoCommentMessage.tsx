import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema, timestampDate } from "@bufbuild/protobuf/wkt";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import dayjs from "dayjs";
import { CheckIcon, TrashIcon } from "lucide-react";
import toast from "react-hot-toast";
import { Link } from "react-router-dom";
import UserAvatar from "@/components/UserAvatar";
import { Button } from "@/components/ui/button";
import { userServiceClient } from "@/connect";
import { userKeys } from "@/hooks/useUserQueries";
import { cn } from "@/lib/utils";
import { type UserNotification, UserNotification_Status } from "@/types/proto/api/v1/user_service_pb";
import { useTranslate } from "@/utils/i18n";

export default function MemoCommentMessage({ notification }: { notification: UserNotification }) {
  const t = useTranslate();
  const cache = useQueryClient();
  const unread = notification.status === UserNotification_Status.UNREAD;
  const preview = notification.preview;
  const update = useMutation({
    mutationFn: async (action: "archive" | "open" | "delete") => {
      if (action === "delete") {
        await userServiceClient.deleteUserNotification({ name: notification.name });
      } else {
        await userServiceClient.updateUserNotification({
          notification: { name: notification.name, status: UserNotification_Status.ARCHIVED },
          updateMask: create(FieldMaskSchema, { paths: ["status"] }),
        });
      }
    },
    onSuccess: (_, action) => {
      if (action !== "open") toast.success(t(action === "delete" ? "message.deleted-successfully" : "message.archived-successfully"));
      return cache.invalidateQueries({ queryKey: userKeys.notifications() });
    },
    onError: () => toast.error(t("diary.actionFailed")),
  });

  const body = (
    <>
      <p className="line-clamp-2 break-words text-sm">
        {preview?.comment ? preview.commentExcerpt || t("diary.mediaOnly") : t("diary.replyGone")}
      </p>
      <p className="mt-2 line-clamp-1 break-all border-l-2 border-primary/30 pl-2 text-xs text-muted-foreground">
        {preview?.original ? preview.originalExcerpt || t("diary.mediaOnly") : t("diary.originalGone")}
      </p>
    </>
  );
  const action = unread ? t("common.archive") : t("common.delete");
  return (
    <article
      className={cn(
        "relative flex gap-3 border-b px-4 py-4 last:border-b-0 [content-visibility:auto] [contain-intrinsic-size:auto_112px]",
        unread && "bg-primary/[0.035]",
      )}
    >
      <UserAvatar className="size-9 shrink-0" avatarUrl={preview?.senderAvatarUrl} />
      <div className="min-w-0 flex-1">
        <div className="flex items-start justify-between gap-2">
          <div className="flex flex-wrap items-center gap-x-2 text-sm">
            {unread && <span className="size-2 rounded-full bg-primary" />}
            <span className="font-semibold">{preview?.senderName || t("diary.unknown")}</span>
            <span className="text-muted-foreground">{t("diary.replied")}</span>
            <time className="text-xs text-muted-foreground">
              {notification.createTime && dayjs(timestampDate(notification.createTime)).format("YYYY-MM-DD HH:mm")}
            </time>
          </div>
          <Button
            size="icon"
            variant="ghost"
            className="-my-1.5 shrink-0"
            title={action}
            aria-label={action}
            disabled={update.isPending}
            onClick={() => update.mutate(unread ? "archive" : "delete")}
          >
            {unread ? <CheckIcon className="size-4" /> : <TrashIcon className="size-4" />}
          </Button>
        </div>
        {preview?.original ? (
          <Link
            to={`/${preview.original}`}
            title={t("diary.openOriginal")}
            className="mt-2 block rounded-lg bg-muted/50 p-3 hover:bg-muted"
            onClick={() => {
              if (unread && !update.isPending) update.mutate("open");
            }}
          >
            {body}
          </Link>
        ) : (
          <div className="mt-2 text-muted-foreground">{body}</div>
        )}
      </div>
    </article>
  );
}
