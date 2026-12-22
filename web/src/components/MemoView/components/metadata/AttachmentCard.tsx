import { VideoThumbnail } from "@/components/ui/video-thumbnail";
import { cn } from "@/lib/utils";
import type { Attachment } from "@/types/proto/api/v1/attachment_service_pb";
import { getAttachmentThumbnailUrl, getAttachmentType, getAttachmentUrl } from "@/utils/attachment";

interface AttachmentCardProps {
  attachment: Attachment;
  className?: string;
}

const AttachmentCard = ({ attachment, className }: AttachmentCardProps) => {
  const attachmentType = getAttachmentType(attachment);
  const sourceUrl = getAttachmentUrl(attachment);
  const thumbnailUrl = getAttachmentThumbnailUrl(attachment);

  if (attachmentType === "image/*") {
    return (
      <img
        src={thumbnailUrl}
        alt={attachment.filename}
        className={cn("w-full h-full object-cover rounded-lg cursor-pointer shadow-sm", className)}
        loading="lazy"
        onError={(e) => {
          const target = e.target as HTMLImageElement;
          if (target.src.includes("?thumbnail=true")) {
            target.src = sourceUrl;
          }
        }}
      />
    );
  }

  if (attachmentType === "video/*") {
    return <VideoThumbnail src={sourceUrl} poster={thumbnailUrl} className={className} />;
  }

  return null;
};

export default AttachmentCard;
