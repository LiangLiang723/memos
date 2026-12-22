import { ArchiveIcon, BellIcon, InboxIcon } from "lucide-react";
import { useState } from "react";
import Empty from "@/components/Empty";
import MemoCommentMessage from "@/components/Inbox/MemoCommentMessage";
import MobileHeader from "@/components/MobileHeader";
import { Button } from "@/components/ui/button";
import { SegmentedControl } from "@/components/ui/segmented-control";
import useMediaQuery from "@/hooks/useMediaQuery";
import { useNotifications } from "@/hooks/useUserQueries";
import { UserNotification, UserNotification_Status, UserNotification_Type } from "@/types/proto/api/v1/user_service_pb";
import { useTranslate } from "@/utils/i18n";

const Inboxes = () => {
  const t = useTranslate();
  const md = useMediaQuery("md");
  const [filter, setFilter] = useState<"all" | "unread" | "archived">("all");

  const { data: allNotifications = [], isError, isLoading, refetch } = useNotifications(true);

  const notifications = allNotifications.filter((notification) => {
    if (filter === "unread") return notification.status === UserNotification_Status.UNREAD;
    if (filter === "archived") return notification.status === UserNotification_Status.ARCHIVED;
    return true;
  });

  const unreadCount = allNotifications.filter((n) => n.status === UserNotification_Status.UNREAD).length;
  const archivedCount = allNotifications.filter((n) => n.status === UserNotification_Status.ARCHIVED).length;

  return (
    <section className="@container w-full max-w-5xl min-h-full flex flex-col justify-start items-center sm:pt-3 md:pt-6 pb-8">
      {!md && <MobileHeader />}
      <div className="w-full px-4 sm:px-6">
        <div className="w-full border border-border/50 flex flex-col justify-start items-start rounded-xl bg-background text-foreground overflow-hidden shadow-sm">
          {/* Header */}
          <div className="w-full px-4 py-4 border-b border-border">
            <div className="flex flex-row justify-between items-center">
              <div className="flex flex-row items-center gap-2">
                <BellIcon className="w-5 h-auto text-muted-foreground" />
                <h1 className="text-xl font-semibold">{t("common.inbox")}</h1>
                {unreadCount > 0 && (
                  <span className="ml-1 px-2 py-0.5 text-xs font-medium rounded-full bg-primary text-primary-foreground">
                    {unreadCount}
                  </span>
                )}
              </div>
            </div>
          </div>

          {/* Filter Tabs */}
          <div className="w-full px-3 py-2 border-b">
            <SegmentedControl<typeof filter>
              label={t("common.inbox")}
              value={filter}
              onChange={setFilter}
              options={[
                {
                  value: "all",
                  label: (
                    <>
                      {t("common.all")} ({allNotifications.length})
                    </>
                  ),
                },
                {
                  value: "unread",
                  label: (
                    <>
                      <InboxIcon className="hidden sm:block" />
                      {t("inbox.unread")} ({unreadCount})
                    </>
                  ),
                },
                {
                  value: "archived",
                  label: (
                    <>
                      <ArchiveIcon className="hidden sm:block" />
                      {t("common.archived")} ({archivedCount})
                    </>
                  ),
                },
              ]}
            />
          </div>
          {/* Notifications List */}
          <div className="w-full">
            {isError ? (
              <Button variant="link" className="w-full my-3" onClick={() => refetch()}>
                {t("calendarView.retry")}
              </Button>
            ) : isLoading ? (
              <div className="h-24 animate-pulse bg-muted/40" role="status" />
            ) : notifications.length === 0 ? (
              <div className="w-full py-16 flex flex-col justify-center items-center">
                <Empty />
                <p className="mt-4 text-sm text-muted-foreground">
                  {filter === "unread" ? t("inbox.no-unread") : filter === "archived" ? t("inbox.no-archived") : t("message.no-data")}
                </p>
              </div>
            ) : (
              <div className="flex flex-col">
                {notifications.map((notification: UserNotification) => {
                  if (notification.type === UserNotification_Type.MEMO_COMMENT) {
                    return <MemoCommentMessage key={notification.name} notification={notification} />;
                  }
                  return null;
                })}
              </div>
            )}
          </div>
        </div>
      </div>
    </section>
  );
};

export default Inboxes;
