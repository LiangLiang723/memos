import { BinaryIcon, BookIcon, FileArchiveIcon, FileAudioIcon, FileEditIcon, FileIcon, FileTextIcon, SheetIcon } from "lucide-react";
import React, { useState } from "react";
import { AudioPlayer } from "@/components/ui/audio-player";
import { Action } from "@/components/ui/button";
import { Dialog, DialogContent, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { VideoThumbnail } from "@/components/ui/video-thumbnail";
import { cn } from "@/lib/utils";
import { Attachment } from "@/types/proto/api/v1/attachment_service_pb";
import { getAttachmentThumbnailUrl, getAttachmentType, getAttachmentUrl, isAnimatedImageMimeType } from "@/utils/attachment";
import { useTranslate } from "@/utils/i18n";
import SquareDiv from "./kit/SquareDiv";
import PreviewImageDialog from "./PreviewImageDialog";

interface Props {
  attachment: Attachment;
  className?: string;
  strokeWidth?: number;
}

const AttachmentIcon = (props: Props) => {
  const t = useTranslate();
  const { attachment } = props;
  const [open, setOpen] = useState(false);
  const resourceType = getAttachmentType(attachment);
  const attachmentUrl = getAttachmentUrl(attachment);
  const previewUrl = isAnimatedImageMimeType(attachment.type) ? attachmentUrl : getAttachmentThumbnailUrl(attachment);
  const className = cn("w-full h-auto", props.className);
  const strokeWidth = props.strokeWidth;

  if (resourceType === "image/*" || resourceType === "video/*") {
    return (
      <>
        <SquareDiv className={cn(className, "flex items-center justify-center overflow-clip")}>
          <Action aria-label={attachment.filename} onClick={() => setOpen(true)} className="size-full">
            {resourceType === "video/*" ? (
              <VideoThumbnail src={attachmentUrl} poster={previewUrl} />
            ) : (
              <img
                alt=""
                className="size-full object-cover"
                src={previewUrl}
                onError={(e) => {
                  // Fallback to original image if thumbnail fails
                  const target = e.target as HTMLImageElement;
                  if (target.src.includes("?thumbnail=true")) {
                    console.warn("Thumbnail failed, falling back to original image:", attachmentUrl);
                    target.src = attachmentUrl;
                  }
                }}
                decoding="async"
                loading="lazy"
              />
            )}
          </Action>
        </SquareDiv>

        <PreviewImageDialog
          open={open}
          onOpenChange={setOpen}
          mediaItems={[
            {
              type: resourceType === "video/*" ? "video" : "image",
              url: attachmentUrl,
              thumbnailUrl: previewUrl,
              filename: attachment.filename,
              mimeType: attachment.type,
            },
          ]}
          initialIndex={0}
        />
      </>
    );
  }

  if (resourceType === "audio/*") {
    return (
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogTrigger asChild>
          <Action aria-label={attachment.filename} className="flex size-full items-center justify-center text-primary">
            <FileAudioIcon strokeWidth={strokeWidth} className="size-1/2 max-w-16" />
          </Action>
        </DialogTrigger>
        <DialogContent aria-describedby={undefined}>
          <DialogTitle className="pr-6 text-left text-base">{t("usage.audio")}</DialogTitle>
          <AudioPlayer src={attachmentUrl} filename={attachment.filename} />
        </DialogContent>
      </Dialog>
    );
  }

  const getAttachmentIcon = () => {
    switch (resourceType) {
      case "text/*":
        return <FileTextIcon strokeWidth={strokeWidth} className="w-full h-auto" />;
      case "application/epub+zip":
        return <BookIcon strokeWidth={strokeWidth} className="w-full h-auto" />;
      case "application/pdf":
        return <BookIcon strokeWidth={strokeWidth} className="w-full h-auto" />;
      case "application/msword":
        return <FileEditIcon strokeWidth={strokeWidth} className="w-full h-auto" />;
      case "application/msexcel":
        return <SheetIcon strokeWidth={strokeWidth} className="w-full h-auto" />;
      case "application/zip":
        return <FileArchiveIcon strokeWidth={strokeWidth} className="w-full h-auto" />;
      case "application/x-java-archive":
        return <BinaryIcon strokeWidth={strokeWidth} className="w-full h-auto" />;
      default:
        return <FileIcon strokeWidth={strokeWidth} className="w-full h-auto" />;
    }
  };

  return (
    <Action aria-label={attachment.filename} onClick={() => window.open(attachmentUrl)} className={cn(className, "max-w-16 opacity-50")}>
      {getAttachmentIcon()}
    </Action>
  );
};

export default React.memo(AttachmentIcon);
