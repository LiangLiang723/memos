import * as exifr from "exifr";
import { LatLng } from "leaflet";
import { DownloadIcon, InfoIcon, PlayIcon, Volume2, VolumeX, X } from "lucide-react";
import React, { useEffect, useMemo, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { LocationPicker } from "@/components/map";
import { resolveLocationLabel } from "@/components/map/geocoding";
import { getMapSettingWithDefaults } from "@/components/map/map-setting";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { useInstance } from "@/contexts/InstanceContext";
import { isAnimatedImageMimeType } from "@/utils/attachment";
import { useTranslate } from "@/utils/i18n";

export interface PreviewMediaItem {
  url: string;
  type: "image" | "video";
  mimeType?: string;
  thumbnailUrl?: string;
  filename?: string;
}

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  imgUrls?: string[];
  mediaItems?: PreviewMediaItem[];
  initialIndex?: number;
}

interface ReadableDetails {
  shotTime: string;
  fileInfo: string;
  shootingParams: string;
  filePath: string;
  location: string;
  latitude?: number;
  longitude?: number;
}

interface LivePhotoDetection {
  loading: boolean;
  canPlay: boolean;
  motionVideoUrl?: string;
}

function PreviewImageDialog({ open, onOpenChange, imgUrls = [], mediaItems, initialIndex = 0 }: Props) {
  const t = useTranslate();
  const { memoRelatedSetting } = useInstance();
  const mapSetting = getMapSettingWithDefaults(memoRelatedSetting.mapSetting);
  const MAX_SCALE = 5;
  const [currentIndex, setCurrentIndex] = useState(initialIndex);
  const [scale, setScale] = useState(1);
  const [translate, setTranslate] = useState({ x: 0, y: 0 });
  const [detailsOpen, setDetailsOpen] = useState(false);
  const [detailsLoading, setDetailsLoading] = useState(false);
  const [detailsError, setDetailsError] = useState<string | null>(null);
  const [readableDetails, setReadableDetails] = useState<ReadableDetails | null>(null);
  const [locationCopied, setLocationCopied] = useState(false);
  const [imageDisplayMode, setImageDisplayMode] = useState<"static" | "motion-video">("static");
  const [isLivePhotoMuted, setIsLivePhotoMuted] = useState(false);
  const [livePhoto, setLivePhoto] = useState<LivePhotoDetection>({ loading: false, canPlay: false });
  const [isDragging, setIsDragging] = useState(false);
  const [swipeOffset, setSwipeOffset] = useState(0);
  const isPanningRef = useRef(false);
  const lastPanRef = useRef({ x: 0, y: 0 });
  const initialPinchDistanceRef = useRef<number | null>(null);
  const initialScaleRef = useRef(1);
  const touchStartRef = useRef<{ x: number; y: number; time: number } | null>(null);
  const swipeEdgeRef = useRef<"left" | "right" | "both" | null>(null);
  const imgRef = useRef<HTMLImageElement | null>(null);
  const frameRef = useRef<HTMLDivElement | null>(null);
  const containerRef = useRef<HTMLDivElement | null>(null);
  const livePhotoCacheRef = useRef<Map<string, { canPlay: boolean; motionVideoUrl?: string }>>(new Map());
  const activeObjectUrlsRef = useRef<Set<string>>(new Set());

  const resolvedMediaItems = useMemo<PreviewMediaItem[]>(() => {
    if (mediaItems && mediaItems.length > 0) {
      return mediaItems;
    }
    return imgUrls.map((url) => ({ url, type: "image" }));
  }, [mediaItems, imgUrls]);

  const safeIndex = Math.max(0, Math.min(currentIndex, Math.max(0, resolvedMediaItems.length - 1)));
  const currentMedia = resolvedMediaItems[safeIndex];
  const isCurrentVideo = currentMedia?.type === "video" || (imageDisplayMode === "motion-video" && !!livePhoto.motionVideoUrl);

  const isLikelyLivePhotoMimeType = (mimeType: string | undefined, url: string): boolean => {
    const normalized = (mimeType || "").toLowerCase();
    if (normalized.includes("jpeg") || normalized.includes("jpg") || normalized.includes("heic") || normalized.includes("heif")) {
      return true;
    }

    const pathname = url.split("?")[0]?.toLowerCase() || "";
    return pathname.endsWith(".jpg") || pathname.endsWith(".jpeg") || pathname.endsWith(".heic") || pathname.endsWith(".heif");
  };

  const hasMotionPhotoMetadata = (metadata: Record<string, unknown>): boolean => {
    const keys = [
      "MotionPhoto",
      "MicroVideo",
      "MicroVideoOffset",
      "MotionPhotoVersion",
      "LivePhotoVideoIndex",
      "StillImageTime",
      "ImageCaptureType",
    ];

    return keys.some((key) => {
      const value = metadata[key];
      if (value === undefined || value === null) return false;
      if (typeof value === "number") return value > 0;
      if (typeof value === "string") {
        const lowered = value.toLowerCase();
        return lowered === "1" || lowered === "true" || lowered.includes("motion") || lowered.includes("live");
      }
      return Boolean(value);
    });
  };

  const readUint32BE = (data: Uint8Array, offset: number): number => {
    if (offset + 3 >= data.length) return 0;
    return (data[offset] << 24) | (data[offset + 1] << 16) | (data[offset + 2] << 8) | data[offset + 3];
  };

  const extractMotionVideoBlob = (arrayBuffer: ArrayBuffer): Blob | null => {
    const data = new Uint8Array(arrayBuffer);
    let ftypIndex = -1;
    for (let i = 0; i <= data.length - 4; i++) {
      if (data[i] === 0x66 && data[i + 1] === 0x74 && data[i + 2] === 0x79 && data[i + 3] === 0x70) {
        ftypIndex = i;
        break;
      }
    }

    if (ftypIndex < 0) return null;

    let start = Math.max(0, ftypIndex - 4);
    const size = readUint32BE(data, start);
    if (size < 8 || size > data.length - start) {
      start = ftypIndex;
    }

    if (start >= data.length) return null;

    return new Blob([data.slice(start)], { type: "video/mp4" });
  };

  const revokeBlobUrl = (url?: string) => {
    if (url && url.startsWith("blob:")) {
      URL.revokeObjectURL(url);
    }
  };

  const formatBytes = (bytes: number): string => {
    if (!Number.isFinite(bytes) || bytes < 0) return "-";
    if (bytes === 0) return "0 B";
    const units = ["B", "KB", "MB", "GB"];
    const unitIndex = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
    const value = bytes / 1024 ** unitIndex;
    return `${value.toFixed(unitIndex === 0 ? 0 : 2)} ${units[unitIndex]}`;
  };

  const formatDateTime = (value: unknown): string => {
    if (!value) return "";
    const date = value instanceof Date ? value : new Date(String(value));
    if (Number.isNaN(date.getTime())) return "";
    return new Intl.DateTimeFormat(undefined, {
      year: "numeric",
      month: "long",
      day: "numeric",
      weekday: "long",
      hour: "2-digit",
      minute: "2-digit",
      hour12: false,
    }).format(date);
  };

  const formatExposureTime = (value: unknown): string => {
    if (typeof value !== "number" || !Number.isFinite(value) || value <= 0) return "";
    if (value >= 1) return `${value.toFixed(value % 1 === 0 ? 0 : 1)}s`;
    const denominator = Math.round(1 / value);
    return denominator > 0 ? `1/${denominator}s` : "";
  };

  const toNumber = (value: unknown): number | null => {
    if (typeof value === "number" && Number.isFinite(value)) return value;
    const parsed = Number(value);
    return Number.isFinite(parsed) ? parsed : null;
  };

  const buildReadableDetails = (
    exifDetails: Record<string, unknown>,
    imageUrl: string,
    blob: Blob,
    imageEl: HTMLImageElement | null,
    locationLabel?: string,
  ): ReadableDetails => {
    const unavailable = "暂无";
    const fileNameFromUrl = (() => {
      const pathname = imageUrl.split("?")[0]?.split("#")[0] || "";
      const leaf = pathname.split("/").pop() || "";
      try {
        return decodeURIComponent(leaf);
      } catch {
        return leaf;
      }
    })();

    const fileName = formatDetailValue(exifDetails.FileName) || formatDetailValue(exifDetails.fileName) || fileNameFromUrl || unavailable;
    const width = imageEl?.naturalWidth || toNumber(exifDetails.ExifImageWidth) || toNumber(exifDetails.ImageWidth) || null;
    const height = imageEl?.naturalHeight || toNumber(exifDetails.ExifImageHeight) || toNumber(exifDetails.ImageHeight) || null;
    const sizePart = formatBytes(blob.size);
    const resolutionPart = width && height ? `${width}x${height}px` : unavailable;

    const make = formatDetailValue(exifDetails.Make);
    const model = formatDetailValue(exifDetails.Model);
    const lens = formatDetailValue(exifDetails.LensModel) || formatDetailValue(exifDetails.LensInfo);
    const fNumber = toNumber(exifDetails.FNumber);
    const exposure = formatExposureTime(exifDetails.ExposureTime);
    const iso = formatDetailValue(exifDetails.ISO);
    const focal = toNumber(exifDetails.FocalLength);
    const focal35 = toNumber(exifDetails.FocalLengthIn35mmFormat);
    const flashRaw = formatDetailValue(exifDetails.Flash);
    const profile =
      formatDetailValue(exifDetails.ProfileName) || formatDetailValue(exifDetails.PresetName) || formatDetailValue(exifDetails.ColorMode);

    const cameraName = [make, model].filter(Boolean).join(" ").trim();
    const exposureParts = [
      fNumber ? `f/${fNumber}` : "",
      exposure,
      iso ? `ISO${iso}` : "",
      focal ? `${focal}mm${focal35 ? `(等效焦距${focal35}mm)` : ""}` : "",
    ].filter(Boolean);
    const cameraParts = [
      [cameraName, lens].filter(Boolean).join(", "),
      exposureParts.join(" "),
      flashRaw ? (flashRaw.toLowerCase().includes("fired") ? "已使用闪光灯" : "未使用闪光灯") : "",
      profile,
    ].filter(Boolean);

    let directory = formatDetailValue(exifDetails.Directory) || formatDetailValue(exifDetails.Path);
    if (directory) {
      const trimmed = directory.trim();
      if (trimmed.startsWith("{") || trimmed.startsWith("[") || /parseType/i.test(trimmed)) {
        directory = "";
      }
    }
    const fullPath = directory ? `${directory}/${fileName}` : fileName;

    const locationName = [
      formatDetailValue(exifDetails.Location),
      formatDetailValue(exifDetails.SubLocation),
      formatDetailValue(exifDetails.City),
      formatDetailValue(exifDetails.State),
      formatDetailValue(exifDetails.Country),
    ]
      .filter(Boolean)
      .join(" ");
    const destinationDistance =
      toNumber(exifDetails.GPSDestDistance) !== null
        ? `${toNumber(exifDetails.GPSDestDistance)}米`
        : formatDetailValue(exifDetails.GPSDestDistance);

    const lat = toNumber(exifDetails.latitude ?? exifDetails.GPSLatitude);
    const lng = toNumber(exifDetails.longitude ?? exifDetails.GPSLongitude);
    const altitude = toNumber(exifDetails.GPSAltitude);
    const gpsText = [
      lat !== null ? `纬度: ${lat.toFixed(6)}` : "",
      lng !== null ? `经度: ${lng.toFixed(6)}` : "",
      altitude !== null ? `海拔: ${altitude}m` : "",
    ]
      .filter(Boolean)
      .join(" · ");
    const locationText =
      locationLabel || (locationName ? (destinationDistance ? `${locationName}附近${destinationDistance}` : locationName) : gpsText);

    const shotTime =
      formatDateTime(exifDetails.DateTimeOriginal) ||
      formatDateTime(exifDetails.CreateDate) ||
      formatDateTime(exifDetails.ModifyDate) ||
      unavailable;

    return {
      shotTime,
      fileInfo: [fileName, sizePart, resolutionPart].filter(Boolean).join("  "),
      shootingParams: cameraParts.join(" ") || unavailable,
      filePath: fullPath || unavailable,
      location: locationText || unavailable,
      latitude: lat ?? undefined,
      longitude: lng ?? undefined,
    };
  };

  const formatDetailValue = (value: unknown): string => {
    if (value === null || value === undefined) return "";
    if (value instanceof Date) return value.toISOString();
    if (typeof value === "number" || typeof value === "boolean" || typeof value === "string") return String(value);
    if (Array.isArray(value)) {
      return value
        .map((item) => formatDetailValue(item))
        .filter(Boolean)
        .join(", ");
    }
    try {
      return JSON.stringify(value);
    } catch {
      return String(value);
    }
  };

  const loadImageDetails = async () => {
    if (!currentMedia || currentMedia.type !== "image") return;

    const imageUrl = currentMedia.url;
    const imageEl = imgRef.current;

    setDetailsLoading(true);
    setDetailsError(null);

    try {
      const response = await fetch(imageUrl);
      if (!response.ok) {
        throw new Error(`加载图片数据失败: ${response.status}`);
      }

      const blob = await response.blob();
      const exifData = await exifr.parse(blob, { tiff: true, xmp: true, icc: true, iptc: true, jfif: true, ihdr: true });
      const exifDetails = exifData && typeof exifData === "object" ? (exifData as Record<string, unknown>) : {};

      const lat = toNumber(exifDetails.latitude ?? exifDetails.GPSLatitude);
      const lng = toNumber(exifDetails.longitude ?? exifDetails.GPSLongitude);
      let locationLabel: string | undefined;
      if (lat !== null && lng !== null) {
        locationLabel = await resolveLocationLabel({
          lat,
          lng,
          provider: mapSetting.provider,
          fallbackLabel: "",
        });
      }

      setReadableDetails(buildReadableDetails(exifDetails, imageUrl, blob, imageEl, locationLabel));
    } catch (error) {
      setReadableDetails(null);
      setDetailsError(error instanceof Error ? error.message : "读取图片详细数据失败");
    } finally {
      setDetailsLoading(false);
    }
  };

  const getMaxOffset = (nextScale: number) => {
    const frame = frameRef.current;
    const image = imgRef.current;
    if (!frame || !image || !image.naturalWidth || !image.naturalHeight) {
      return { x: 0, y: 0 };
    }

    const frameWidth = frame.clientWidth;
    const frameHeight = frame.clientHeight;
    const imageAspect = image.naturalWidth / image.naturalHeight;
    const frameAspect = frameWidth / frameHeight;

    const baseWidth = imageAspect > frameAspect ? frameWidth : frameHeight * imageAspect;
    const baseHeight = imageAspect > frameAspect ? frameWidth / imageAspect : frameHeight;

    return {
      x: Math.max(0, (baseWidth * nextScale - frameWidth) / 2),
      y: Math.max(0, (baseHeight * nextScale - frameHeight) / 2),
    };
  };

  const clampTranslate = (nextScale: number, nextTranslate: { x: number; y: number }) => {
    const maxOffset = getMaxOffset(nextScale);
    return {
      x: Math.min(maxOffset.x, Math.max(-maxOffset.x, nextTranslate.x)),
      y: Math.min(maxOffset.y, Math.max(-maxOffset.y, nextTranslate.y)),
    };
  };

  useEffect(() => {
    setCurrentIndex(initialIndex);
  }, [initialIndex]);

  useEffect(() => {
    setScale(1);
    setTranslate({ x: 0, y: 0 });
    initialPinchDistanceRef.current = null;
    initialScaleRef.current = 1;
    isPanningRef.current = false;
    setDetailsOpen(false);
    setReadableDetails(null);
    setDetailsError(null);
    setLocationCopied(false);
    setImageDisplayMode("static");
  }, [currentIndex, open]);

  useEffect(() => {
    const detectLivePhoto = async () => {
      if (!open || !currentMedia || currentMedia.type !== "image") {
        setLivePhoto({ loading: false, canPlay: false });
        return;
      }

      const pathname = currentMedia.url.split("?")[0]?.toLowerCase() || "";
      const isAnimated =
        (currentMedia.mimeType && isAnimatedImageMimeType(currentMedia.mimeType)) ||
        pathname.endsWith(".gif") ||
        pathname.endsWith(".webp") ||
        pathname.endsWith(".apng");
      if (isAnimated) {
        setLivePhoto({ loading: false, canPlay: true, motionVideoUrl: undefined });
        return;
      }

      if (!isLikelyLivePhotoMimeType(currentMedia.mimeType, currentMedia.url)) {
        setLivePhoto({ loading: false, canPlay: false });
        return;
      }

      const cached = livePhotoCacheRef.current.get(currentMedia.url);
      if (cached) {
        setLivePhoto({ loading: false, ...cached });
        return;
      }

      setLivePhoto({ loading: true, canPlay: false });

      try {
        const response = await fetch(currentMedia.url);
        if (!response.ok) {
          setLivePhoto({ loading: false, canPlay: false });
          return;
        }

        const arrayBuffer = await response.arrayBuffer();
        const metadata = ((await exifr.parse(arrayBuffer, {
          tiff: true,
          xmp: true,
          icc: false,
          iptc: false,
          jfif: true,
          ihdr: true,
        })) || {}) as Record<string, unknown>;

        const metadataDetected = hasMotionPhotoMetadata(metadata);
        const motionBlob = extractMotionVideoBlob(arrayBuffer);
        const motionVideoUrl = motionBlob ? URL.createObjectURL(motionBlob) : undefined;

        if (motionVideoUrl) {
          activeObjectUrlsRef.current.add(motionVideoUrl);
        }

        const next = {
          canPlay: Boolean(motionVideoUrl),
          motionVideoUrl,
        };

        if (!next.canPlay && !metadataDetected) {
          livePhotoCacheRef.current.set(currentMedia.url, next);
          setLivePhoto({ loading: false, ...next });
          return;
        }

        livePhotoCacheRef.current.set(currentMedia.url, next);
        setLivePhoto({ loading: false, ...next });
      } catch {
        setLivePhoto({ loading: false, canPlay: false });
      }
    };

    void detectLivePhoto();
  }, [open, currentMedia]);

  useEffect(() => {
    return () => {
      for (const item of activeObjectUrlsRef.current) {
        revokeBlobUrl(item);
      }
      activeObjectUrlsRef.current.clear();
      for (const item of livePhotoCacheRef.current.values()) {
        revokeBlobUrl(item.motionVideoUrl);
      }
      livePhotoCacheRef.current.clear();
    };
  }, []);

  useEffect(() => {
    if (!detailsOpen || !open || isCurrentVideo) return;
    void loadImageDetails();
  }, [detailsOpen, open, currentIndex, isCurrentVideo, mapSetting.provider]);

  useEffect(() => {
    if (!open || isCurrentVideo) return;

    const handleResize = () => {
      setTranslate((prev) => clampTranslate(scale, prev));
    };

    window.addEventListener("resize", handleResize);
    return () => window.removeEventListener("resize", handleResize);
  }, [open, scale, isCurrentVideo]);

  const onMouseMove = (e: MouseEvent) => {
    if (!isPanningRef.current || isCurrentVideo) return;
    if (scale <= 1) return;
    setTranslate(clampTranslate(scale, { x: e.clientX - lastPanRef.current.x, y: e.clientY - lastPanRef.current.y }));
  };

  const onMouseUp = () => {
    isPanningRef.current = false;
    document.removeEventListener("mousemove", onMouseMove);
    document.removeEventListener("mouseup", onMouseUp);
  };

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (!open) return;

      switch (event.key) {
        case "Escape":
          onOpenChange(false);
          break;
        case "ArrowRight":
          setCurrentIndex((prev) => Math.min(prev + 1, resolvedMediaItems.length - 1));
          break;
        case "ArrowLeft":
          setCurrentIndex((prev) => Math.max(prev - 1, 0));
          break;
        default:
          break;
      }
    };

    document.addEventListener("keydown", handleKeyDown);
    return () => document.removeEventListener("keydown", handleKeyDown);
  }, [open, onOpenChange, resolvedMediaItems.length]);

  const handleClose = () => {
    onOpenChange(false);
  };

  const handleBackdropClick = (event: React.MouseEvent<HTMLDivElement>) => {
    const target = event.target as HTMLElement;

    if (target.closest("button")) {
      return;
    }

    if (target.tagName === "IMG" || target.tagName === "VIDEO") {
      const frame = frameRef.current;
      const media = target as HTMLImageElement | HTMLVideoElement;

      // Extract natural dimensions depending on the element type
      const naturalWidth = target.tagName === "IMG" ? (media as HTMLImageElement).naturalWidth : (media as HTMLVideoElement).videoWidth;
      const naturalHeight = target.tagName === "IMG" ? (media as HTMLImageElement).naturalHeight : (media as HTMLVideoElement).videoHeight;

      if (frame && naturalWidth && naturalHeight) {
        const frameRect = frame.getBoundingClientRect();
        const frameWidth = frameRect.width;
        const frameHeight = frameRect.height;

        const mediaAspect = naturalWidth / naturalHeight;
        const frameAspect = frameWidth / frameHeight;

        let baseWidth = mediaAspect > frameAspect ? frameWidth : frameHeight * mediaAspect;
        let baseHeight = mediaAspect > frameAspect ? frameWidth / mediaAspect : frameHeight;

        baseWidth *= scale;
        baseHeight *= scale;

        const centerX = frameRect.left + frameWidth / 2 + translate.x;
        const centerY = frameRect.top + frameHeight / 2 + translate.y;

        const left = centerX - baseWidth / 2;
        const right = centerX + baseWidth / 2;
        const top = centerY - baseHeight / 2;
        const bottom = centerY + baseHeight / 2;

        if (event.clientX >= left && event.clientX <= right && event.clientY >= top && event.clientY <= bottom) {
          return; // Click is within the exact rendered image
        }
      }
    }

    handleClose();
  };

  const handleCopyLocation = async () => {
    if (!readableDetails || !readableDetails.location || readableDetails.location === "暂无") return;
    try {
      await navigator.clipboard.writeText(readableDetails.location);
      setLocationCopied(true);
      window.setTimeout(() => setLocationCopied(false), 1500);
    } catch {
      setLocationCopied(false);
    }
  };

  const handlePlayAnimated = () => {
    if (!currentMedia || currentMedia.type !== "image") return;
    if (!livePhoto.canPlay) return;
    setImageDisplayMode("motion-video");
  };

  const getDownloadFilename = (media: PreviewMediaItem): string => {
    if (media.filename) return media.filename;

    try {
      const pathname = new URL(media.url, window.location.origin).pathname;
      const filename = pathname.split("/").pop();
      if (filename) return decodeURIComponent(filename);
    } catch {
      // Fall back to a generic name when the preview URL is not parseable.
    }

    return media.type === "video" ? "video" : "image";
  };

  const handleDownload = () => {
    if (!currentMedia) return;

    const link = document.createElement("a");
    link.href = currentMedia.url;
    link.download = getDownloadFilename(currentMedia);
    link.rel = "noopener";
    document.body.appendChild(link);
    link.click();
    link.remove();
  };

  if (!resolvedMediaItems.length) return null;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        showCloseButton={false}
        className="!w-[100vw] !h-[100dvh] !max-w-[100vw] !max-h-[100dvh] p-0 border-0 shadow-none bg-transparent"
        aria-describedby="image-preview-description"
      >
        <DialogTitle className="sr-only">{currentMedia.filename || "媒体预览"}</DialogTitle>
        <div className="fixed top-[max(1rem,env(safe-area-inset-top))] left-0 right-0 z-50 px-4 flex items-center justify-between pointer-events-none">
          {/* 左侧：照片详情 */}
          <div className="flex-1 pointer-events-auto flex justify-start">
            {!isCurrentVideo && (
              <Button
                onClick={() => setDetailsOpen((prev) => !prev)}
                variant="secondary"
                size="sm"
                className="rounded-full bg-popover/20 hover:bg-popover/30 border-border/20 backdrop-blur-sm text-popover-foreground"
                aria-label="切换照片详情"
              >
                <InfoIcon className="!h-4 !w-4" />
                <span>照片详情</span>
              </Button>
            )}
          </div>

          {/* 中间：播放动图和静音按钮 */}
          <div className="flex-[2] pointer-events-auto flex items-center justify-center">
            {!isCurrentVideo && livePhoto.canPlay && imageDisplayMode !== "motion-video" && (
              <div className="flex items-center gap-2">
                <Button
                  onClick={handlePlayAnimated}
                  variant="secondary"
                  size="sm"
                  className="rounded-full bg-popover/20 hover:bg-popover/30 border-border/20 backdrop-blur-sm text-popover-foreground flex-shrink-0"
                  aria-label="播放动图一次"
                >
                  <PlayIcon className="!h-4 !w-4" />
                  <span>播放动图</span>
                </Button>
                <Button
                  onClick={(e) => {
                    e.stopPropagation();
                    setIsLivePhotoMuted(!isLivePhotoMuted);
                  }}
                  variant="secondary"
                  size="icon"
                  className="h-8 w-8 rounded-full bg-popover/20 hover:bg-popover/30 border-border/20 backdrop-blur-sm text-popover-foreground flex-shrink-0"
                  aria-label={isLivePhotoMuted ? "取消静音" : "静音"}
                >
                  {isLivePhotoMuted ? <VolumeX className="h-4 w-4" /> : <Volume2 className="h-4 w-4" />}
                </Button>
              </div>
            )}
          </div>

          {/* 右侧：关闭按钮 */}
          <div className="flex-1 flex justify-end items-center gap-2 pointer-events-auto">
            <Button
              onClick={handleClose}
              variant="secondary"
              size="icon"
              className="rounded-full bg-popover/20 hover:bg-popover/30 border-border/20 backdrop-blur-sm"
              aria-label={t("common.close")}
              title={t("common.close")}
            >
              <X className="h-4 w-4 text-popover-foreground" />
            </Button>
          </div>
        </div>

        <div className="fixed bottom-[max(1rem,env(safe-area-inset-bottom))] left-4 z-50">
          <Button
            onClick={handleDownload}
            variant="secondary"
            size="icon"
            className="rounded-full bg-popover/20 hover:bg-popover/30 border-border/20 backdrop-blur-sm"
            aria-label={t("common.download")}
            title={t("common.download")}
          >
            <DownloadIcon className="h-4 w-4 text-popover-foreground" />
          </Button>
        </div>

        <div className="fixed bottom-[max(1rem,env(safe-area-inset-bottom))] left-1/2 transform -translate-x-1/2 z-50">
          <div className="flex items-center gap-2">
            {resolvedMediaItems.length > 1 && (
              <>
                <Button
                  variant="secondary"
                  size="sm"
                  className="hidden sm:inline-flex rounded-full bg-popover/20 hover:bg-popover/30 border-border/20 backdrop-blur-sm text-popover-foreground"
                  aria-label="上一张"
                  onClick={() => setCurrentIndex((prev) => Math.max(prev - 1, 0))}
                  disabled={safeIndex === 0}
                >
                  上一张
                </Button>
                <Button
                  variant="secondary"
                  size="sm"
                  className="hidden sm:inline-flex rounded-full bg-popover/20 hover:bg-popover/30 border-border/20 backdrop-blur-sm text-popover-foreground"
                  aria-label="下一张"
                  onClick={() => setCurrentIndex((prev) => Math.min(prev + 1, resolvedMediaItems.length - 1))}
                  disabled={safeIndex === resolvedMediaItems.length - 1}
                >
                  下一张
                </Button>
              </>
            )}

            {!isCurrentVideo && (
              <Button
                variant="secondary"
                size="sm"
                className="rounded-full bg-popover/20 hover:bg-popover/30 border-border/20 backdrop-blur-sm text-popover-foreground"
                aria-label="恢复原始比例"
                onClick={() => {
                  setScale(1);
                  setTranslate({ x: 0, y: 0 });
                  initialPinchDistanceRef.current = null;
                  initialScaleRef.current = 1;
                }}
              >
                恢复原始比例
              </Button>
            )}
          </div>
        </div>

        {detailsOpen && !isCurrentVideo && (
          <div className="fixed top-16 left-4 z-50 w-[min(34rem,calc(100vw-2rem))] max-h-[calc(100dvh-9rem)] overflow-auto rounded-lg border border-border/40 bg-popover/90 text-popover-foreground backdrop-blur-md shadow-lg">
            <div className="sticky top-0 z-10 flex items-center justify-between gap-2 px-3 py-2 border-b border-border/40 bg-popover/95">
              <span className="text-sm font-medium">照片详细数据</span>
              <Button variant="ghost" size="icon-sm" onClick={() => setDetailsOpen(false)} aria-label="关闭照片详情">
                <X className="h-4 w-4" />
              </Button>
            </div>

            <div className="px-3 py-2 text-xs space-y-3">
              {detailsLoading && <p className="text-muted-foreground">正在读取图片数据...</p>}
              {!detailsLoading && detailsError && <p className="text-destructive break-all">{detailsError}</p>}
              {!detailsLoading && !detailsError && !readableDetails && <p className="text-muted-foreground">未读取到可展示的数据</p>}

              {!detailsLoading && !detailsError && readableDetails && (
                <div className="space-y-2 text-sm">
                  <p className="break-all">
                    <span className="text-muted-foreground">拍摄时间：</span>
                    {readableDetails.shotTime}
                  </p>
                  <p className="break-all">
                    <span className="text-muted-foreground">文件信息：</span>
                    {readableDetails.fileInfo}
                  </p>
                  <p className="break-all">
                    <span className="text-muted-foreground">拍摄参数：</span>
                    {readableDetails.shootingParams}
                  </p>
                  <p className="break-all flex items-center gap-2">
                    <span>
                      <span className="text-muted-foreground">拍摄地点：</span>
                      {readableDetails.location}
                    </span>
                    {readableDetails.location !== "暂无" && (
                      <Button variant="outline" size="sm" className="h-6 px-2 text-xs" onClick={handleCopyLocation}>
                        {locationCopied ? "已复制" : "复制"}
                      </Button>
                    )}
                  </p>
                  {readableDetails.location !== "暂无" &&
                    readableDetails.latitude !== undefined &&
                    readableDetails.longitude !== undefined && (
                      <div className="overflow-hidden rounded-lg border border-border/40">
                        <LocationPicker latlng={new LatLng(readableDetails.latitude, readableDetails.longitude)} readonly={true} />
                      </div>
                    )}
                </div>
              )}
            </div>
          </div>
        )}

        <div
          ref={containerRef}
          className="w-full h-full flex items-center justify-center px-4 sm:px-8 overflow-hidden touch-none"
          style={{
            paddingTop: "calc(env(safe-area-inset-top) + 4.5rem)",
            paddingBottom: "calc(env(safe-area-inset-bottom) + 6.5rem)",
          }}
          onClick={handleBackdropClick}
        >
          <div
            ref={frameRef}
            className="relative w-full h-full max-w-[1200px] max-h-full border border-transparent bg-transparent rounded-lg overflow-hidden"
            style={{
              touchAction: "none",
              maxWidth: "100%",
              maxHeight: "100%",
            }}
            onWheel={(e) => {
              if (isCurrentVideo) return;
              e.preventDefault();
              const delta = -e.deltaY * 0.0015;
              const newScale = Math.max(1, Math.min(MAX_SCALE, scale * (1 + delta)));
              setScale(newScale);
              setTranslate((prev) => clampTranslate(newScale, prev));
            }}
            onMouseDown={(e) => {
              if (isCurrentVideo || e.button !== 0) return;
              isPanningRef.current = true;
              lastPanRef.current = { x: e.clientX - translate.x, y: e.clientY - translate.y };
              (e.target as Element).ownerDocument?.addEventListener("mousemove", onMouseMove);
              (e.target as Element).ownerDocument?.addEventListener("mouseup", onMouseUp);
            }}
            onTouchStart={(e) => {
              if (e.touches.length === 2) {
                if (isCurrentVideo) return;
                const dx = e.touches[0].clientX - e.touches[1].clientX;
                const dy = e.touches[0].clientY - e.touches[1].clientY;
                initialPinchDistanceRef.current = Math.hypot(dx, dy);
                initialScaleRef.current = scale;
              } else if (e.touches.length === 1) {
                isPanningRef.current = true;
                setIsDragging(true);
                const t = e.touches[0];
                lastPanRef.current = { x: t.clientX - translate.x, y: t.clientY - translate.y };
                touchStartRef.current = { x: t.clientX, y: t.clientY, time: Date.now() };

                if (scale === 1) {
                  swipeEdgeRef.current = "both";
                } else {
                  if (isCurrentVideo) return;
                  const maxOffset = getMaxOffset(scale);
                  if (translate.x >= maxOffset.x - 0.5) swipeEdgeRef.current = "left";
                  else if (translate.x <= -maxOffset.x + 0.5) swipeEdgeRef.current = "right";
                  else swipeEdgeRef.current = null;
                }
              }
            }}
            onTouchMove={(e) => {
              if (e.touches.length === 2 && initialPinchDistanceRef.current) {
                if (isCurrentVideo) return;
                const dx = e.touches[0].clientX - e.touches[1].clientX;
                const dy = e.touches[0].clientY - e.touches[1].clientY;
                const dist = Math.hypot(dx, dy);
                const ratio = dist / initialPinchDistanceRef.current;
                const newScale = Math.max(1, Math.min(MAX_SCALE, initialScaleRef.current * ratio));
                setScale(newScale);
                setTranslate((prev) => clampTranslate(newScale, prev));
                e.preventDefault();
              } else if (e.touches.length === 1 && isPanningRef.current) {
                const t = e.touches[0];
                const dx = touchStartRef.current ? t.clientX - touchStartRef.current.x : 0;
                const dy = touchStartRef.current ? t.clientY - touchStartRef.current.y : 0;

                if (scale > 1) {
                  if (isCurrentVideo) return;
                  if (
                    (swipeEdgeRef.current === "left" && dx > 0 && Math.abs(dx) > Math.abs(dy)) ||
                    (swipeEdgeRef.current === "right" && dx < 0 && Math.abs(dx) > Math.abs(dy))
                  ) {
                    let sOffset = dx;
                    const cWidth = frameRef.current?.clientWidth || window.innerWidth;
                    if (sOffset > cWidth + 11) sOffset = cWidth + 11;
                    if (sOffset < -(cWidth + 11)) sOffset = -(cWidth + 11);
                    setSwipeOffset(sOffset);
                    e.preventDefault();
                  } else {
                    setTranslate(
                      clampTranslate(scale, {
                        x: t.clientX - lastPanRef.current.x,
                        y: t.clientY - lastPanRef.current.y,
                      }),
                    );
                    e.preventDefault();
                  }
                } else if (Math.abs(dx) > Math.abs(dy)) {
                  // Prevent browser back/forward swipe gestures when swiping horizontally at scale 1
                  let sOffset = dx;
                  const cWidth = frameRef.current?.clientWidth || window.innerWidth;
                  if (sOffset > cWidth + 11) sOffset = cWidth + 11;
                  if (sOffset < -(cWidth + 11)) sOffset = -(cWidth + 11);
                  setSwipeOffset(sOffset);
                  e.preventDefault();
                }
              }
            }}
            onTouchEnd={(e) => {
              if (e.touches.length < 2) {
                initialPinchDistanceRef.current = null;
                initialScaleRef.current = scale;
              }

              if (e.touches.length === 0) {
                if (touchStartRef.current && e.changedTouches.length > 0) {
                  const t = e.changedTouches[0];
                  const dx = t.clientX - touchStartRef.current.x;
                  const dy = t.clientY - touchStartRef.current.y;
                  const dt = Date.now() - touchStartRef.current.time;

                  const threshold = Math.min(window.innerWidth / 4, 150);
                  const isQuickSwipe = Math.abs(dx) > 50 && Math.abs(dx) > Math.abs(dy) && dt < 400;
                  const isLongSwipe = Math.abs(dx) > threshold;
                  const containerWidth = frameRef.current?.clientWidth || window.innerWidth;
                  const GAP = 11;

                  // Clamp dx so it doesn't overshoot into next-next image bounds
                  let clampedDx = dx;
                  if (clampedDx > containerWidth + GAP) clampedDx = containerWidth + GAP;
                  if (clampedDx < -(containerWidth + GAP)) clampedDx = -(containerWidth + GAP);

                  if (isQuickSwipe || isLongSwipe) {
                    if (dx > 0 && (swipeEdgeRef.current === "left" || swipeEdgeRef.current === "both")) {
                      if (safeIndex > 0) {
                        flushSync(() => {
                          setIsDragging(true);
                          setCurrentIndex((prev) => Math.max(prev - 1, 0));
                          setScale(1);
                          setTranslate({ x: 0, y: 0 });
                          setSwipeOffset(clampedDx - (containerWidth + GAP));
                        });
                        frameRef.current?.getBoundingClientRect(); // force layout

                        requestAnimationFrame(() => {
                          setIsDragging(false);
                          setSwipeOffset(0);
                        });
                      } else {
                        setIsDragging(false);
                        setSwipeOffset(0);
                      }
                    } else if (dx < 0 && (swipeEdgeRef.current === "right" || swipeEdgeRef.current === "both")) {
                      if (safeIndex < resolvedMediaItems.length - 1) {
                        flushSync(() => {
                          setIsDragging(true);
                          setCurrentIndex((prev) => Math.min(prev + 1, resolvedMediaItems.length - 1));
                          setScale(1);
                          setTranslate({ x: 0, y: 0 });
                          setSwipeOffset(clampedDx + (containerWidth + GAP));
                        });
                        frameRef.current?.getBoundingClientRect(); // force layout

                        requestAnimationFrame(() => {
                          setIsDragging(false);
                          setSwipeOffset(0);
                        });
                      } else {
                        setIsDragging(false);
                        setSwipeOffset(0);
                      }
                    } else {
                      setIsDragging(false);
                      setSwipeOffset(0);
                    }
                  } else {
                    setIsDragging(false);
                    setSwipeOffset(0);
                  }
                } else {
                  setIsDragging(false);
                  setSwipeOffset(0);
                }

                isPanningRef.current = false;
                touchStartRef.current = null;
                swipeEdgeRef.current = null;
              }
            }}
          >
            {/* Gallery Track for Swiping */}
            <div
              className={`w-full h-full flex items-center justify-center`}
              style={{
                transform: `translateX(${swipeOffset}px)`,
                transition: isDragging ? "none" : "transform 0.4s cubic-bezier(0.25, 1, 0.5, 1)",
              }}
            >
              {resolvedMediaItems.map((media, i) => {
                if (Math.abs(i - safeIndex) > 1) return null; // Render only +/- 1
                if (i === safeIndex - 1 && swipeOffset < 0) return null;
                if (i === safeIndex + 1 && swipeOffset > 0) return null;

                const isCurrent = i === safeIndex;
                let hOffset = "0px";
                if (i < safeIndex) hOffset = `calc(-100% - 13px)`;
                if (i > safeIndex) hOffset = `calc(100% + 13px)`;

                return (
                  <div
                    key={media.url}
                    className="absolute top-0 bottom-0 w-full h-full flex items-center justify-center pointer-events-none"
                    style={
                      isCurrent
                        ? {
                            left: hOffset,
                            transform: `translate(${translate.x}px, ${translate.y}px) scale(${scale})`,
                            transformOrigin: "center center",
                            transition: isDragging ? "transform 0s" : "transform 0.3s ease-out",
                            pointerEvents: "auto",
                          }
                        : {
                            left: hOffset,
                            pointerEvents: "none",
                          }
                    }
                  >
                    {media.type === "video" ? (
                      <video
                        ref={(el) => {
                          if (el && !isCurrent) el.pause();
                        }}
                        key={`vid-${media.url}`}
                        src={media.url ? media.url + "#t=0.1" : undefined}
                        controls={isCurrent}
                        className="block w-full h-full object-contain"
                        preload="metadata"
                        playsInline
                        x5-video-player-type="h5"
                      />
                    ) : (
                      <>
                        <img
                          ref={isCurrent && imageDisplayMode !== "motion-video" ? imgRef : undefined}
                          src={media.thumbnailUrl || media.url}
                          alt={`Preview image ${i + 1}`}
                          className="block w-full h-full object-contain select-none absolute inset-0"
                          draggable={false}
                          loading="eager"
                          decoding="async"
                          onLoad={() => {
                            if (isCurrent) setTranslate((prev) => clampTranslate(scale, prev));
                          }}
                          onError={(event) => {
                            const target = event.target as HTMLImageElement;
                            if (target.src.includes("?thumbnail=true")) {
                              target.src = media.url || target.src;
                            }
                          }}
                        />
                        {isCurrent &&
                          imageDisplayMode === "motion-video" &&
                          (livePhoto.motionVideoUrl ? (
                            <video
                              ref={(el) => {
                                if (el && !isCurrent) el.pause();
                              }}
                              src={livePhoto.motionVideoUrl}
                              autoPlay
                              muted={isLivePhotoMuted}
                              playsInline
                              className="block w-full h-full object-contain absolute inset-0 z-10"
                              onEnded={() => setImageDisplayMode("static")}
                            />
                          ) : (
                            <img
                              ref={imgRef}
                              src={media.url}
                              alt={`Preview animated ${i + 1}`}
                              className="block w-full h-full object-contain select-none absolute inset-0 z-10"
                              draggable={false}
                              loading="eager"
                              decoding="async"
                            />
                          ))}
                      </>
                    )}
                  </div>
                );
              })}
            </div>
          </div>
        </div>

        <div id="image-preview-description" className="sr-only">
          媒体预览对话框。按 Escape 关闭，或点击媒体外区域关闭。
        </div>
      </DialogContent>
    </Dialog>
  );
}

export default PreviewImageDialog;
