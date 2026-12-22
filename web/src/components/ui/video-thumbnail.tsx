import { FilmIcon, PlayIcon } from "lucide-react";
import { useEffect, useState } from "react";
import { cn } from "@/lib/utils";

interface Props {
  src: string;
  poster?: string;
  className?: string;
  controls?: boolean;
}

// Local drafts have no server thumbnail yet. Decode off screen so an Android
// video surface never covers the grid or intercepts taps on its controls.
function useDraftPoster(src: string | undefined) {
  const [frame, setFrame] = useState<{ src: string; url: string }>();
  useEffect(() => {
    if (!src) return;
    const video = document.createElement("video");
    video.muted = true;
    video.playsInline = true;
    video.preload = "auto";
    const release = () => {
      video.onloadedmetadata = video.onseeked = video.onerror = null;
      video.removeAttribute("src");
      video.load();
    };
    video.onloadedmetadata = () => {
      video.currentTime = Math.min(0.6, video.duration / 3 || 0);
    };
    video.onseeked = () => {
      const scale = Math.min(1, 600 / Math.max(video.videoWidth, video.videoHeight));
      const canvas = document.createElement("canvas");
      canvas.width = Math.max(1, Math.round(video.videoWidth * scale));
      canvas.height = Math.max(1, Math.round(video.videoHeight * scale));
      try {
        canvas.getContext("2d")?.drawImage(video, 0, 0, canvas.width, canvas.height);
        setFrame({ src, url: canvas.toDataURL("image/jpeg", 0.8) });
      } catch {
        // A cross-origin video may still play, even when its pixels cannot be read.
      } finally {
        release();
      }
    };
    video.onerror = release;
    video.src = src;
    return release;
  }, [src]);
  return frame?.src === src ? frame?.url : undefined;
}

export function VideoThumbnail({ src, poster, className, controls }: Props) {
  const [failed, setFailed] = useState<string>();
  const serverPoster = poster !== failed ? poster : undefined;
  const draft = useDraftPoster(!serverPoster && src.startsWith("blob:") ? src : undefined);
  const cover = serverPoster || draft;
  if (controls) {
    return <video src={src} poster={cover} className={cn("size-full object-cover", className)} controls playsInline preload="none" />;
  }
  return (
    <span className={cn("relative flex size-full items-center justify-center overflow-hidden bg-muted text-muted-foreground", className)}>
      {cover ? (
        <img
          key={cover}
          src={cover}
          alt=""
          loading="lazy"
          decoding="async"
          className="size-full object-cover"
          onError={() => setFailed(cover)}
        />
      ) : (
        <FilmIcon className="size-2/3 opacity-20" />
      )}
      <span className="pointer-events-none absolute flex aspect-square w-1/3 max-w-11 items-center justify-center rounded-full border border-white/40 bg-black/50 text-white">
        <PlayIcon className="ml-[5%] size-1/2 fill-current" />
      </span>
    </span>
  );
}
