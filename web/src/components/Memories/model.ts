import type { DiaryEntry, DiaryMedia } from "@/types/proto/api/v1/diary_service_pb";

export type Memory = DiaryEntry & { date: string; month: string; year: string };
export type Frame = { entry: Memory; file: DiaryMedia };
export type YearMonth = { year: string; month: string };
export const tabs = ["today", "album", "timeline", "year"] as const;
export type MemoryTab = (typeof tabs)[number];
const two = (n: number) => String(n).padStart(2, "0");
export const localDate = (date: Date) => `${date.getFullYear()}-${two(date.getMonth() + 1)}-${two(date.getDate())}`;
export const validDate = (text: string) => /^\d{4}-\d{2}-\d{2}$/.test(text) && localDate(new Date(text + "T12:00:00")) === text;

export function memories(entries: DiaryEntry[]): Memory[] {
  return entries.flatMap((entry) => {
    if (!entry.createTime) return [];
    const date = localDate(new Date(Number(entry.createTime.seconds) * 1000));
    return [{ ...entry, date, year: date.slice(0, 4), month: date.slice(5, 7) }];
  });
}

export function ageInMonths(birthday: string, date: string) {
  if (!birthday || date < birthday || !validDate(birthday) || !validDate(date)) return undefined;
  const [y, m, d] = date.split("-").map(Number);
  const [by, bm, bd] = birthday.split("-").map(Number);
  const anniversary = Math.min(bd, new Date(y, m, 0).getDate());
  return (y - by) * 12 + m - bm - Number(d < anniversary);
}

export function onThisDay(items: Memory[], date: string) {
  return items.filter((item) => item.year < date.slice(0, 4) && item.date.slice(5) === date.slice(5));
}

export function filterPeriod(items: Memory[], period: YearMonth) {
  return items.filter((item) => (!period.year || item.year === period.year) && (!period.month || item.month === period.month));
}
export function byMonth<T>(items: T[], date: (item: T) => string) {
  const groups = new Map<string, T[]>();
  for (const item of items) {
    const key = date(item).slice(0, 7);
    const group = groups.get(key) ?? [];
    group.push(item);
    groups.set(key, group);
  }
  return Array.from(groups.entries());
}
export const isPhoto = (a: DiaryMedia) => a.type.startsWith("image/");
export const isVideo = (a: DiaryMedia) => a.type.startsWith("video/");
export const frames = (items: Memory[]): Frame[] =>
  items.flatMap((entry) => (entry.hidden ? [] : entry.media.filter((a) => isPhoto(a) || isVideo(a)).map((file) => ({ entry, file }))));

function ranked(counts: Map<string, number>) {
  return [...counts].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]));
}

export function summarize(items: Memory[]) {
  const tags = new Map<string, number>(),
    places = new Map<string, number>();
  const months = Array<number>(12).fill(0);
  const days = new Set<string>();
  let photos = 0,
    videos = 0,
    voices = 0;
  for (const item of items) {
    days.add(item.date);
    months[Number(item.month) - 1]++;
    if (item.hidden) continue;
    for (const a of item.media) {
      if (isPhoto(a)) photos++;
      else if (isVideo(a)) videos++;
      else if (a.type.startsWith("audio/")) voices++;
    }
    for (const tag of new Set(item.tags)) tags.set(tag, (tags.get(tag) ?? 0) + 1);
    const place = item.place.trim();
    if (place) places.set(place, (places.get(place) ?? 0) + 1);
  }
  return { tags: ranked(tags), places: ranked(places), days: days.size, months, photos, videos, voices };
}
