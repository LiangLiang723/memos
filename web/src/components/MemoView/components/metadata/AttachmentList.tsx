import { FileAudioIcon, FileIcon, PaperclipIcon } from "lucide-react";
import { useMemo, useState } from "react";
import { Action } from "@/components/ui/button";
import type { Attachment } from "@/types/proto/api/v1/attachment_service_pb";
import { getAttachmentThumbnailUrl, getAttachmentType, getAttachmentUrl } from "@/utils/attachment";
import { formatFileSize, getFileTypeLabel } from "@/utils/format";
import { useTranslate } from "@/utils/i18n";
import PreviewImageDialog from "../../../PreviewImageDialog";
import AttachmentCard from "./AttachmentCard";
import SectionHeader from "./SectionHeader";

interface AttachmentListProps {
  attachments: Attachment[];
}

const isImageAttachment = (attachment: Attachment): boolean => getAttachmentType(attachment) === "image/*";
const isVideoAttachment = (attachment: Attachment): boolean => getAttachmentType(attachment) === "video/*";
const isAudioAttachment = (attachment: Attachment): boolean => getAttachmentType(attachment) === "audio/*";

const separateAttachments = (attachments: Attachment[]) => {
  const visual: Attachment[] = [];
  const audio: Attachment[] = [];
  const docs: Attachment[] = [];

  for (const attachment of attachments) {
    if (isImageAttachment(attachment) || isVideoAttachment(attachment)) {
      visual.push(attachment);
    } else if (isAudioAttachment(attachment)) {
      audio.push(attachment);
    } else {
      docs.push(attachment);
    }
  }

  return { visual, audio, docs };
};

const DocumentItem = ({ attachment }: { attachment: Attachment }) => {
  const fileTypeLabel = getFileTypeLabel(attachment.type);
  const fileSizeLabel = attachment.size ? formatFileSize(Number(attachment.size)) : undefined;

  return (
    <div className="flex items-center gap-1 px-1 py-1 rounded text-xs text-muted-foreground hover:text-foreground hover:bg-accent/20 transition-colors whitespace-nowrap">
      <div className="shrink-0 w-5 h-5 rounded overflow-hidden bg-muted/40 flex items-center justify-center">
        <FileIcon className="w-3 h-3 text-muted-foreground" />
      </div>
      <div className="flex items-center gap-1 min-w-0">
        <span className="text-xs truncate" title={attachment.filename}>
          {attachment.filename}
        </span>
        <div className="flex items-center gap-1 text-xs text-muted-foreground shrink-0">
          <span className="text-muted-foreground/50">•</span>
          <span>{fileTypeLabel}</span>
          {fileSizeLabel && (
            <>
              <span className="text-muted-foreground/50">•</span>
              <span>{fileSizeLabel}</span>
            </>
          )}
        </div>
      </div>
    </div>
  );
};

const AudioItem = ({ attachment }: { attachment: Attachment }) => {
  const sourceUrl = getAttachmentUrl(attachment);

  return (
    <div className="flex flex-col gap-1 px-1 py-1">
      <div className="flex items-center gap-1 text-xs text-muted-foreground">
        <FileAudioIcon className="w-3 h-3 shrink-0" />
        <span className="truncate" title={attachment.filename}>
          {attachment.filename}
        </span>
      </div>
      <audio src={sourceUrl} controls preload="metadata" className="w-full h-8" />
    </div>
  );
};

interface VisualItemProps {
  attachment: Attachment;
  onVisualClick: (attachment: Attachment) => void;
}

const VisualItem = ({ attachment, onVisualClick }: VisualItemProps) => {
  const handleClick = () => {
    onVisualClick(attachment);
  };

  return (
    <Action
      aria-label={attachment.filename}
      className="aspect-square rounded-lg overflow-hidden bg-muted/40 border border-border hover:border-accent/50 shadow-sm transition-all cursor-pointer"
      onClick={handleClick}
    >
      <AttachmentCard attachment={attachment} className="rounded-none" />
    </Action>
  );
};

const VisualGrid = ({ attachments, onVisualClick }: { attachments: Attachment[]; onVisualClick: (attachment: Attachment) => void }) => (
  <div className="grid grid-cols-3 lg:grid-cols-5 gap-1.5">
    {attachments.map((attachment) => (
      <VisualItem key={attachment.name} attachment={attachment} onVisualClick={onVisualClick} />
    ))}
  </div>
);

const AudioList = ({ attachments }: { attachments: Attachment[] }) => (
  <div className="flex flex-col gap-1">
    {attachments.map((attachment) => (
      <AudioItem key={attachment.name} attachment={attachment} />
    ))}
  </div>
);

const DocsList = ({ attachments }: { attachments: Attachment[] }) => (
  <div className="flex flex-col gap-0.5">
    {attachments.map((attachment) => (
      <a key={attachment.name} href={getAttachmentUrl(attachment)} download title={`Download ${attachment.filename}`}>
        <DocumentItem attachment={attachment} />
      </a>
    ))}
  </div>
);

const Divider = () => <div className="border-t mt-1 border-border opacity-60" />;

const AttachmentList = ({ attachments }: AttachmentListProps) => {
  const t = useTranslate();
  const [previewImage, setPreviewImage] = useState<{
    open: boolean;
    mediaItems: { url: string; type: "image" | "video"; mimeType?: string; thumbnailUrl?: string; filename?: string }[];
    index: number;
  }>({
    open: false,
    mediaItems: [],
    index: 0,
  });

  const { visual, audio, docs } = useMemo(() => separateAttachments(attachments), [attachments]);
  const visualMediaItems = useMemo(
    () =>
      visual.map((attachment) => ({
        url: getAttachmentUrl(attachment),
        type: isVideoAttachment(attachment) ? ("video" as const) : ("image" as const),
        mimeType: attachment.type,
        thumbnailUrl: getAttachmentThumbnailUrl(attachment),
        filename: attachment.filename,
      })),
    [visual],
  );

  // Count only non-visual attachments for "Attachments" label
  const nonVisualAttachmentCount = audio.length + docs.length;

  // If there are no non-visual attachments, only show media grid (image/video) or nothing.
  if (nonVisualAttachmentCount === 0) {
    if (visual.length === 0) {
      return null;
    }

    const handleVisualClick = (attachment: Attachment) => {
      const sourceUrl = getAttachmentUrl(attachment);
      const index = visualMediaItems.findIndex((item) => item.url === sourceUrl);
      if (index >= 0) {
        setPreviewImage({ open: true, mediaItems: visualMediaItems, index });
      }
    };

    return (
      <>
        <VisualGrid attachments={visual} onVisualClick={handleVisualClick} />
        <PreviewImageDialog
          open={previewImage.open}
          onOpenChange={(open: boolean) => setPreviewImage((prev) => ({ ...prev, open }))}
          mediaItems={previewImage.mediaItems}
          initialIndex={previewImage.index}
        />
      </>
    );
  }

  const handleVisualClick = (attachment: Attachment) => {
    const sourceUrl = getAttachmentUrl(attachment);
    const index = visualMediaItems.findIndex((item) => item.url === sourceUrl);
    if (index >= 0) {
      setPreviewImage({ open: true, mediaItems: visualMediaItems, index });
    }
  };

  return (
    <>
      {visual.length > 0 && (
        <div className="w-full">
          <VisualGrid attachments={visual} onVisualClick={handleVisualClick} />
        </div>
      )}

      <div className="w-full rounded-lg border border-border bg-muted/20 overflow-hidden shadow-sm">
        <SectionHeader icon={PaperclipIcon} title={t("common.attachments")} count={nonVisualAttachmentCount} />

        <div className="p-1.5 flex flex-col gap-1">
          {audio.length > 0 && <AudioList attachments={audio} />}

          {audio.length > 0 && docs.length > 0 && <Divider />}

          {docs.length > 0 && <DocsList attachments={docs} />}
        </div>
      </div>

      <PreviewImageDialog
        open={previewImage.open}
        onOpenChange={(open: boolean) => setPreviewImage((prev) => ({ ...prev, open }))}
        mediaItems={previewImage.mediaItems}
        initialIndex={previewImage.index}
      />
    </>
  );
};

export default AttachmentList;
