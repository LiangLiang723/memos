import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useInfiniteQuery } from "@tanstack/react-query";
import dayjs from "dayjs";
import { ExternalLinkIcon, PaperclipIcon } from "lucide-react";
import { useMemo, useState } from "react";
import { Link } from "react-router-dom";
import AttachmentIcon from "@/components/AttachmentIcon";
import Empty from "@/components/Empty";
import MobileHeader from "@/components/MobileHeader";
import { Button } from "@/components/ui/button";
import { SearchInput } from "@/components/ui/input";
import { attachmentServiceClient } from "@/connect";
import { extractUserIdFromName } from "@/helpers/resource-names";
import useCurrentUser from "@/hooks/useCurrentUser";
import useMediaQuery from "@/hooks/useMediaQuery";
import { useViewScope } from "@/hooks/useViewScope";
import i18n from "@/i18n";

import type { Attachment } from "@/types/proto/api/v1/attachment_service_pb";
import { useTranslate } from "@/utils/i18n";

const PAGE_SIZE = 50;

const groupAttachmentsByDate = (attachments: Attachment[]): Map<string, Attachment[]> => {
  const grouped = new Map<string, Attachment[]>();
  const sorted = [...attachments].sort((a, b) => {
    const aTime = a.createTime ? timestampDate(a.createTime) : undefined;
    const bTime = b.createTime ? timestampDate(b.createTime) : undefined;
    return dayjs(bTime).unix() - dayjs(aTime).unix();
  });

  for (const attachment of sorted) {
    const createTime = attachment.createTime ? timestampDate(attachment.createTime) : undefined;
    const monthKey = dayjs(createTime).format("YYYY-MM");
    const group = grouped.get(monthKey) ?? [];
    group.push(attachment);
    grouped.set(monthKey, group);
  }

  return grouped;
};

const filterAttachments = (attachments: Attachment[], searchQuery: string): Attachment[] => {
  if (!searchQuery.trim()) return attachments;
  const query = searchQuery.toLowerCase();
  return attachments.filter((attachment) => attachment.filename.toLowerCase().includes(query));
};

interface AttachmentItemProps {
  attachment: Attachment;
}

const AttachmentItem = ({ attachment }: AttachmentItemProps) => (
  <div className="w-full h-auto flex flex-col justify-start items-start">
    <div className="w-full h-0 pb-[100%] relative overflow-hidden rounded-lg border border-border/50 bg-muted/40 shadow-sm cursor-pointer transition-all duration-200 hover:border-accent/50 hover:shadow-md hover:-translate-y-0.5">
      <div className="absolute inset-0 flex items-center justify-center">
        <AttachmentIcon attachment={attachment} strokeWidth={0.5} />
      </div>
    </div>
    <div className="w-full max-w-full flex flex-row justify-between items-center mt-1 px-1">
      <p className="text-xs shrink text-muted-foreground truncate">{attachment.filename}</p>
      {attachment.memo && (
        <Link to={`/${attachment.memo}`} className="text-primary hover:opacity-80 transition-opacity shrink-0 ml-1" aria-label="View memo">
          <ExternalLinkIcon className="w-3 h-3" />
        </Link>
      )}
    </div>
  </div>
);

const Attachments = () => {
  const t = useTranslate();
  const md = useMediaQuery("md");
  const currentUser = useCurrentUser();
  const [searchQuery, setSearchQuery] = useState("");
  const scope = useViewScope("attachments");
  const filter = scope === "mine" && currentUser ? "creator_id == " + extractUserIdFromName(currentUser.name) : "";
  const { data, isLoading, isError, isFetchingNextPage, hasNextPage, fetchNextPage, refetch } = useInfiniteQuery({
    queryKey: ["attachments", currentUser?.name, scope],
    enabled: !!currentUser,
    initialPageParam: "",
    queryFn: ({ pageParam, signal }) =>
      attachmentServiceClient.listAttachments({ filter, pageToken: pageParam, pageSize: PAGE_SIZE }, { signal }),
    getNextPageParam: (page) => page.nextPageToken || undefined,
    staleTime: 0,
    gcTime: 0,
  });
  const attachments = useMemo(() => data?.pages.flatMap((page) => page.attachments) ?? [], [data]);

  // Memoized computed values
  const filteredAttachments = useMemo(() => filterAttachments(attachments, searchQuery), [attachments, searchQuery]);

  const usedAttachments = useMemo(() => filteredAttachments.filter((attachment) => attachment.memo), [filteredAttachments]);

  const groupedAttachments = useMemo(() => groupAttachmentsByDate(usedAttachments), [usedAttachments]);

  return (
    <section className="@container w-full max-w-5xl min-h-full flex flex-col justify-start items-center sm:pt-3 md:pt-6 pb-8">
      {!md && <MobileHeader />}
      <div className="w-full px-4 sm:px-6">
        <div className="w-full border border-border/50 flex flex-col justify-start items-start px-4 py-3 rounded-xl bg-background shadow-sm text-foreground">
          <div className="relative w-full flex flex-row justify-between items-center">
            <p className="py-1 flex flex-row justify-start items-center select-none opacity-80">
              <PaperclipIcon className="w-6 h-auto mr-1 opacity-80" />
              <span className="text-lg">{t("common.attachments")}</span>
            </p>
            <SearchInput
              value={searchQuery}
              placeholder={t("common.search")}
              onChange={(e) => setSearchQuery(e.target.value)}
              className="max-w-44"
            />
          </div>
          <div className="w-full flex flex-col justify-start items-start mt-4 mb-6">
            {isLoading ? (
              <div className="w-full h-32 flex flex-col justify-center items-center">
                <p className="w-full text-center text-base my-6 mt-8">{t("resource.fetching-data")}</p>
              </div>
            ) : (
              <>
                {usedAttachments.length === 0 ? (
                  <div className="w-full mt-8 mb-8 flex flex-col justify-center items-center italic">
                    <Empty />
                    <p className="mt-4 text-muted-foreground">{t("message.no-data")}</p>
                  </div>
                ) : (
                  <>
                    <div className={"w-full h-auto px-2 flex flex-col justify-start items-start gap-y-8"}>
                      {Array.from(groupedAttachments.entries()).map(([monthStr, attachments]) => {
                        return (
                          <div key={monthStr} className="w-full flex flex-row justify-start items-start">
                            <div className="w-16 sm:w-24 pt-4 sm:pl-4 flex flex-col justify-start items-start">
                              <span className="text-sm opacity-60">{dayjs(monthStr).year()}</span>
                              <span className="font-medium text-xl">
                                {dayjs(monthStr).toDate().toLocaleString(i18n.language, { month: "short" })}
                              </span>
                            </div>
                            <div className="w-full max-w-[calc(100%-4rem)] sm:max-w-[calc(100%-6rem)] grid grid-cols-3 sm:grid-cols-4 md:grid-cols-5 gap-4">
                              {attachments.map((attachment) => (
                                <AttachmentItem key={attachment.name} attachment={attachment} />
                              ))}
                            </div>
                          </div>
                        );
                      })}
                    </div>
                  </>
                )}
                {isError ? (
                  <Button variant="ghost" onClick={() => refetch()}>
                    {t("calendarView.retry")}
                  </Button>
                ) : (
                  hasNextPage && (
                    <Button className="mt-4" variant="outline" size="sm" onClick={() => fetchNextPage()} disabled={isFetchingNextPage}>
                      {isFetchingNextPage ? t("resource.fetching-data") : t("memo.load-more")}
                    </Button>
                  )
                )}
              </>
            )}
          </div>
        </div>
      </div>
    </section>
  );
};

export default Attachments;
