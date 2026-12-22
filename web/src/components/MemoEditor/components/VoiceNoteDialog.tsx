import { AudioLinesIcon, FolderOpenIcon, MicIcon, PauseIcon, PlayIcon, SquareIcon } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { FileInput } from "@/components/ui/input";
import { formatFileSize } from "@/utils/format";
import { useTranslate } from "@/utils/i18n";

type Phase = "idle" | "asking" | "recording" | "paused" | "finishing";
const maxSeconds = 1800;

function release(recorder: MediaRecorder | null) {
  if (!recorder) return;
  recorder.ondataavailable = recorder.onstop = recorder.onerror = null;
  if (recorder.state !== "inactive") recorder.stop();
  for (const track of recorder.stream.getTracks()) track.stop();
}

export default function VoiceNoteDialog({ close, attach }: { close: () => void; attach: (file: File) => void }) {
  const t = useTranslate();
  const supports = !!navigator.mediaDevices?.getUserMedia && typeof MediaRecorder !== "undefined";
  const audioInput = useRef<HTMLInputElement>(null);
  const nativeInput = useRef<HTMLInputElement>(null);
  const recorder = useRef<MediaRecorder | null>(null);
  const generation = useRef(0);
  const [phase, setPhase] = useState<Phase>("idle");
  const [seconds, setSeconds] = useState(0);
  const [file, setFile] = useState<File>();
  const [url, setUrl] = useState("");
  const [error, setError] = useState("");
  const active = phase === "recording" || phase === "paused";

  useEffect(
    () => () => {
      generation.current++;
      release(recorder.current);
      recorder.current = null;
    },
    [],
  );
  useEffect(() => {
    if (!file) {
      setUrl("");
      return;
    }
    const src = URL.createObjectURL(file);
    setUrl(src);
    return () => URL.revokeObjectURL(src);
  }, [file]);
  useEffect(() => {
    if (phase !== "recording") return;
    const timer = window.setInterval(() => setSeconds((n) => n + 1), 1000);
    return () => window.clearInterval(timer);
  }, [phase]);

  const stop = () => {
    if (!recorder.current || recorder.current.state === "inactive") return;
    recorder.current.stop();
    setPhase("finishing");
  };
  useEffect(() => {
    if (seconds >= maxSeconds && recorder.current?.state === "recording") {
      recorder.current.stop();
      setPhase("finishing");
    }
  }, [seconds]);
  const record = async () => {
    if (!supports) {
      nativeInput.current?.click();
      return;
    }
    const id = ++generation.current;
    setError("");
    setSeconds(0);
    setPhase("asking");
    let stream: MediaStream | undefined;
    try {
      stream = await navigator.mediaDevices.getUserMedia({ audio: true });
      if (id !== generation.current) {
        for (const t of stream.getTracks()) t.stop();
        return;
      }
      const type = ["audio/webm;codecs=opus", "audio/mp4", "audio/ogg;codecs=opus"].find((x) => MediaRecorder.isTypeSupported(x));
      const rec = new MediaRecorder(stream, type ? { mimeType: type } : undefined);
      recorder.current = rec;
      const chunks: Blob[] = [];
      rec.ondataavailable = (event) => {
        if (event.data.size) chunks.push(event.data);
      };
      rec.onerror = () => {
        release(rec);
        recorder.current = null;
        setPhase("idle");
        setError(t("voice.failed"));
      };
      rec.onstop = () => {
        const mime = (rec.mimeType || chunks[0]?.type || "audio/webm").split(";")[0];
        const ext = mime.includes("mp4") ? "m4a" : mime.includes("ogg") ? "ogg" : "webm";
        const audio = new File(chunks, `voice-${Date.now()}.${ext}`, { type: mime });
        release(rec);
        recorder.current = null;
        if (id !== generation.current) return;
        if (audio.size) setFile(audio);
        else setError(t("voice.failed"));
        setPhase("idle");
      };
      rec.start(1000);
      setPhase("recording");
    } catch {
      for (const track of stream?.getTracks() ?? []) track.stop();
      if (id === generation.current) {
        recorder.current = null;
        setPhase("idle");
        setError(t("voice.failed"));
      }
    }
  };
  const pick = (input: HTMLInputElement) => {
    const audio = input.files?.[0];
    input.value = "";
    if (!audio) return;
    if (audio.size === 0 || (!audio.type.startsWith("audio/") && !/\.(aac|m4a|mp3|ogg|opus|wav|webm|amr)$/i.test(audio.name))) {
      setError(t("voice.invalid"));
      return;
    }
    setFile(audio);
    setError("");
  };
  const pause = () => {
    const rec = recorder.current;
    if (!rec) return;
    if (rec.state === "recording") {
      rec.pause();
      setPhase("paused");
    } else if (rec.state === "paused") {
      rec.resume();
      setPhase("recording");
    }
  };
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) close();
      }}
    >
      <DialogContent
        onInteractOutside={(event) => {
          if (active || file) event.preventDefault();
        }}
      >
        <DialogHeader>
          <DialogTitle>{t("voice.title")}</DialogTitle>
          <DialogDescription>{t(supports ? "voice.description" : "voice.native")}</DialogDescription>
        </DialogHeader>
        <FileInput ref={audioInput} accept="audio/*,.opus,.m4a,.amr" onChange={(e) => pick(e.currentTarget)} />
        <FileInput ref={nativeInput} accept="audio/*" capture="user" onChange={(e) => pick(e.currentTarget)} />
        <div className="flex flex-col items-center gap-3 rounded-xl bg-muted/60 px-3 py-6">
          <AudioLinesIcon className={phase === "recording" ? "size-9 animate-pulse text-destructive" : "size-9 text-primary"} />
          {file ? (
            <>
              <div className="max-w-full truncate text-sm">
                {file.name} · {formatFileSize(file.size)}
              </div>
              <audio controls className="max-w-full" src={url} />
            </>
          ) : (
            <>
              <div className="font-mono text-3xl tabular-nums">
                {String(Math.floor(seconds / 60)).padStart(2, "0")}:{String(seconds % 60).padStart(2, "0")}
              </div>
              <div className="flex flex-wrap justify-center gap-2">
                {active ? (
                  <>
                    <Button variant="outline" onClick={pause}>
                      {phase === "paused" ? <PlayIcon /> : <PauseIcon />}
                      {t(phase === "paused" ? "voice.resume" : "voice.pause")}
                    </Button>
                    <Button onClick={stop}>
                      <SquareIcon />
                      {t("voice.stop")}
                    </Button>
                  </>
                ) : (
                  <>
                    <Button disabled={phase !== "idle"} onClick={record}>
                      <MicIcon />
                      {t(supports ? "voice.start" : "voice.system")}
                    </Button>
                    <Button variant="outline" disabled={phase !== "idle"} onClick={() => audioInput.current?.click()}>
                      <FolderOpenIcon />
                      {t("voice.pick")}
                    </Button>
                  </>
                )}
              </div>
            </>
          )}
        </div>
        {error && (
          <p className="text-sm text-destructive" role="alert">
            {error}
          </p>
        )}
        <DialogFooter>
          <Button variant="ghost" onClick={close}>
            {t("common.cancel")}
          </Button>
          {file && (
            <>
              <Button
                variant="outline"
                onClick={() => {
                  setSeconds(0);
                  setFile(undefined);
                }}
              >
                {t("voice.again")}
              </Button>
              <Button
                onClick={() => {
                  attach(file);
                  close();
                }}
              >
                {t("voice.add")}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
