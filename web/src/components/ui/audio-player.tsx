import { DownloadIcon, LoaderIcon, PauseIcon, PlayIcon, XIcon } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { useTranslate } from "@/utils/i18n";

interface AudioPlayerProps {
  src: string;
  filename: string;
  className?: string;
  onRemove?: () => void;
}

const speeds = [1, 1.25, 1.5, 2, 0.75];
let current: HTMLAudioElement | undefined;

function timeLabel(seconds: number) {
  return `${Math.floor(seconds / 60)}:${String(Math.floor(seconds % 60)).padStart(2, "0")}`;
}

export function AudioPlayer(props: AudioPlayerProps) {
  return <Track key={props.src} {...props} />;
}

function Track({ src, filename, className, onRemove }: AudioPlayerProps) {
  const t = useTranslate();
  const ref = useRef<HTMLAudioElement>(null);
  const [playing, setPlaying] = useState(false);
  const [waiting, setWaiting] = useState(false);
  const [failed, setFailed] = useState(false);
  const [position, setPosition] = useState(0);
  const [duration, setDuration] = useState(0);
  const [speed, setSpeed] = useState(0);

  useEffect(() => {
    const audio = ref.current;
    if (!audio) return;
    // Opening a long feed should not fetch metadata for every recording.
    const observer = new IntersectionObserver(
      ([entry]) => {
        if (!entry.isIntersecting) return;
        audio.preload = "metadata";
        observer.disconnect();
      },
      { rootMargin: "200px" },
    );
    if (audio.parentElement) observer.observe(audio.parentElement);
    return () => {
      observer.disconnect();
      audio.pause();
      if (current === audio) current = undefined;
    };
  }, []);

  const updateDuration = (audio: HTMLAudioElement) => {
    if (Number.isFinite(audio.duration)) setDuration(audio.duration);
  };
  const toggle = async () => {
    const audio = ref.current;
    if (!audio) return;
    if (!audio.paused) {
      audio.pause();
      return;
    }
    setFailed(false);
    if (audio.error) audio.load();
    setWaiting(true);
    try {
      await audio.play();
    } catch (error) {
      if (!(error instanceof DOMException && error.name === "AbortError")) setFailed(true);
    } finally {
      setWaiting(false);
    }
  };
  const changeSpeed = () => {
    if (!ref.current) return;
    const next = (speed + 1) % speeds.length;
    ref.current.playbackRate = speeds[next];
    setSpeed(next);
  };
  const label = playing ? t("voice.pause") : t("audioPlayer.play");
  const progress = duration ? Math.min(100, (position / duration) * 100) : 0;
  return (
    <div
      className={cn(
        "flex w-full min-w-0 items-center gap-3 rounded-xl border border-border bg-muted/30 px-3 py-2 text-foreground",
        className,
      )}
    >
      <audio
        ref={ref}
        src={src}
        preload="none"
        onDurationChange={(e) => updateDuration(e.currentTarget)}
        onLoadedMetadata={(e) => updateDuration(e.currentTarget)}
        onTimeUpdate={(e) => setPosition(e.currentTarget.currentTime)}
        onPlay={(e) => {
          if (current && current !== e.currentTarget) current.pause();
          current = e.currentTarget;
          setPlaying(true);
        }}
        onPause={() => {
          setPlaying(false);
          setWaiting(false);
        }}
        onWaiting={() => setWaiting(true)}
        onPlaying={() => setWaiting(false)}
        onEnded={(e) => {
          setDuration(e.currentTarget.currentTime);
          setPlaying(false);
        }}
        onError={() => {
          setFailed(true);
          setWaiting(false);
          setPlaying(false);
        }}
      />
      <Button type="button" size="icon-lg" className="rounded-full" title={label} aria-label={`${label} ${filename}`} onClick={toggle}>
        {waiting ? (
          <LoaderIcon className="size-5 animate-spin" />
        ) : playing ? (
          <PauseIcon className="size-5 fill-current" />
        ) : (
          <PlayIcon className="ml-0.5 size-5 fill-current" />
        )}
      </Button>
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-1">
          <span className="min-w-0 flex-1 truncate text-left text-sm font-medium" title={filename}>
            {filename}
          </span>
          <Button
            type="button"
            variant="ghost"
            size="xs"
            className="px-1.5 text-xs text-muted-foreground tabular-nums"
            onClick={changeSpeed}
            aria-label={`${t("audioPlayer.speed")} ${speeds[speed]}×`}
            title={t("audioPlayer.speed")}
          >
            {speeds[speed]}×
          </Button>
          <Button asChild variant="ghost" size="icon-xs" className="text-muted-foreground">
            <a href={src} download={filename} title={t("common.download")} aria-label={`${t("common.download")} ${filename}`}>
              <DownloadIcon className="size-4" />
            </a>
          </Button>
          {onRemove && (
            <Button
              type="button"
              variant="ghost"
              size="icon-xs"
              onClick={onRemove}
              aria-label={t("common.remove")}
              className="hover:text-destructive"
            >
              <XIcon className="size-4" />
            </Button>
          )}
        </div>
        {failed ? (
          <p role="status" className="py-1 text-xs text-muted-foreground">
            {t("audioPlayer.unavailable")}
          </p>
        ) : (
          <div className="flex items-center gap-2 text-[11px] text-muted-foreground tabular-nums">
            <input
              type="range"
              min={0}
              max={duration || 1}
              step={0.1}
              value={duration ? Math.min(position, duration) : 0}
              aria-label={t("audioPlayer.seek")}
              aria-valuetext={timeLabel(position)}
              disabled={!duration}
              className="h-8 w-full min-w-0 cursor-pointer appearance-none rounded-sm bg-transparent bg-no-repeat accent-primary outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-default [&::-webkit-slider-thumb]:size-3 [&::-webkit-slider-thumb]:appearance-none [&::-webkit-slider-thumb]:rounded-full [&::-webkit-slider-thumb]:bg-primary [&::-moz-range-thumb]:border-none [&::-moz-range-thumb]:bg-primary"
              style={{
                backgroundImage: `linear-gradient(to right, var(--primary) ${progress}%, var(--border) ${progress}%)`,
                backgroundSize: "100% 4px",
                backgroundPosition: "center",
              }}
              onChange={(e) => {
                if (!ref.current) return;
                ref.current.currentTime = e.currentTarget.valueAsNumber;
                setPosition(ref.current.currentTime);
              }}
            />
            <span className="shrink-0">
              {timeLabel(position)} / {duration ? timeLabel(duration) : "–:––"}
            </span>
          </div>
        )}
      </div>
    </div>
  );
}
