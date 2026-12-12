import { Code, ConnectError } from "@connectrpc/connect";
import { attachmentServiceClient } from "@/connect";
import type { Attachment, UploadAttachmentResponse } from "@/types/proto/api/v1/attachment_service_pb";
import type { LocalFile } from "../types/attachment";

const CHUNK_SIZE = 2 * 1024 * 1024;
const SESSION_TTL = 30 * 60 * 1000;
type Session = { id?: string; key?: string; owner: string };
const sessions = new WeakMap<LocalFile, Session>();

// A resumed selection must match the original bytes, not just its filename and size.
// HTTP origins do not expose Web Crypto in most browsers. Load the portable
// SHA-256 implementation only for a large upload on such origins.
async function sessionKey(file: File, owner: string, signal: AbortSignal): Promise<string | undefined> {
  if (file.size <= CHUNK_SIZE) return;
  const subtle = globalThis.crypto?.subtle;
  const portable = subtle ? undefined : (await import("@noble/hashes/sha2.js")).sha256;
  const hash = async (bytes: ArrayBuffer): Promise<ArrayBuffer> => {
    if (portable) return new Uint8Array(portable(new Uint8Array(bytes))).buffer;
    return subtle.digest("SHA-256", bytes);
  };
  const digests: BlobPart[] = [JSON.stringify([owner, file.name, file.type, file.size])];
  for (let offset = 0; offset < file.size; offset += CHUNK_SIZE) {
    signal.throwIfAborted();
    digests.push(await hash(await file.slice(offset, offset + CHUNK_SIZE).arrayBuffer()));
  }
  const digest = await hash(await new Blob(digests).arrayBuffer());
  return "memos.upload." + Array.from(new Uint8Array(digest), (v) => v.toString(16).padStart(2, "0")).join("");
}

function remember(session: Session) {
  if (!session.key) return;
  try {
    if (session.id) sessionStorage.setItem(session.key, JSON.stringify({ id: session.id, expires: Date.now() + SESSION_TTL }));
    else sessionStorage.removeItem(session.key);
  } catch {
    // Storage may be disabled in embedded browsers.
  }
}

async function retry<T>(operation: () => Promise<T>, signal: AbortSignal): Promise<T> {
  for (let attempt = 0; ; attempt++) {
    signal.throwIfAborted();
    try {
      return await operation();
    } catch (error) {
      if (
        signal.aborted ||
        attempt >= 3 ||
        !(error instanceof ConnectError) ||
        ![Code.Unavailable, Code.DeadlineExceeded, Code.Unknown].includes(error.code)
      )
        throw error;
      await new Promise((resolve) => window.setTimeout(resolve, 400 * 2 ** attempt));
    }
  }
}

async function uploadFile(item: LocalFile, owner: string, signal: AbortSignal, onProgress: (bytes: number) => void): Promise<Attachment> {
  const { file } = item;
  let session = sessions.get(item);
  if (!session || session.owner !== owner) {
    const key = await sessionKey(file, owner, signal);
    signal.throwIfAborted();
    session = { key, owner };
    sessions.set(item, session);
    if (key) {
      try {
        const stored = JSON.parse(sessionStorage.getItem(key) ?? "null");
        if (typeof stored?.id === "string" && stored.expires > Date.now()) session.id = stored.id;
      } catch {
        /* In-memory sessions work without storage. */
      }
    }
  }
  const opts = { signal, timeoutMs: 90_000 };
  let response: UploadAttachmentResponse | undefined;
  if (session.id) {
    const id = session.id;
    try {
      response = await retry<UploadAttachmentResponse>(
        () => attachmentServiceClient.uploadAttachment({ upload: { case: "uploadId", value: id } }, opts),
        signal,
      );
    } catch (error) {
      if (!(error instanceof ConnectError && error.code === Code.NotFound)) throw error;
      session.id = undefined;
      remember(session);
    }
  }
  if (!response) {
    // Open separately. A lost create response can only leave an empty expiring session.
    response = await retry<UploadAttachmentResponse>(
      () =>
        attachmentServiceClient.uploadAttachment(
          {
            upload: {
              case: "spec",
              value: {
                totalSize: BigInt(file.size),
                attachment: { filename: file.name, type: file.type },
              },
            },
          },
          opts,
        ),
      signal,
    );
    session.id = response.uploadId;
    remember(session);
  }
  const uploadId = response.uploadId;
  while (!response.attachment) {
    signal.throwIfAborted();
    const offset: number = Number(response.committedSize);
    const end = Math.min(file.size, offset + Math.min(response.maxChunkSize, CHUNK_SIZE));
    if (!uploadId || response.maxChunkSize <= 0 || offset < 0 || offset > file.size) throw new Error("Invalid upload session");
    onProgress(offset);
    const data = new Uint8Array(await file.slice(offset, end).arrayBuffer());
    response = await retry<UploadAttachmentResponse>(
      () =>
        attachmentServiceClient.uploadAttachment(
          {
            upload: { case: "uploadId", value: uploadId },
            data,
            writeOffset: BigInt(offset),
            finishWrite: end === file.size,
          },
          opts,
        ),
      signal,
    );
    if (Number(response.committedSize) !== end || (!response.attachment && end === file.size)) throw new Error("Incomplete upload");
    remember(session);
  }
  signal.throwIfAborted();
  session.id = undefined;
  remember(session);
  sessions.delete(item);
  onProgress(file.size);
  return response.attachment;
}

function cancel(item: LocalFile) {
  const session = sessions.get(item);
  if (session?.id) {
    const id = session.id;
    session.id = undefined;
    remember(session);
    void attachmentServiceClient
      .uploadAttachment({ upload: { case: "uploadId", value: id }, cancel: true }, { timeoutMs: 5000 })
      .catch(() => {});
  }
  sessions.delete(item);
}

export const uploadService = { uploadFile, cancel };
