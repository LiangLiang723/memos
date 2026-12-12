import { strict as assert } from "node:assert";
import { test } from "node:test";
import { ageInMonths, byMonth, filterPeriod, frames, memories, onThisDay, summarize, validDate } from "../src/components/Memories/model.ts";

function entry(day, fields = {}) {
  return {
    name: "memos/" + day,
    createTime: { seconds: BigInt(new Date(day).getTime() / 1000) },
    hidden: false,
    tags: [],
    place: "",
    media: [],
    ...fields,
  };
}

test("birthdays at month boundaries, leap years and earlier entries", () => {
  assert.equal(ageInMonths("2024-02-29", "2025-02-28"), 12);
  assert.equal(ageInMonths("2024-02-29", "2025-02-27"), 11);
  assert.equal(ageInMonths("2024-01-31", "2024-02-29"), 1);
  assert.equal(ageInMonths("2024-01-31", "2024-02-28"), 0);
  assert.equal(ageInMonths("2024-01-31", "2024-01-01"), undefined);
  assert.equal(ageInMonths("", "2026-01-31"), undefined);
  assert.equal(validDate("2025-02-29"), false);
  assert.equal(validDate("2024-02-29"), true);
});

test("on this day only uses earlier years with identical local month and day", () => {
  const items = memories(["2026-12-12", "2025-12-12", "2024-12-11", "2023-12-12"].map((d) => entry(d + "T12:00:00")));
  assert.deepEqual(
    onThisDay(items, "2026-12-12").map((item) => item.year),
    ["2025", "2023"],
  );
  assert.equal(filterPeriod(items, { year: "2025", month: "12" }).length, 1);
  assert.equal(filterPeriod(items, { year: "", month: "11" }).length, 0);
  assert.deepEqual(
    byMonth(items, (item) => item.date).map(([key]) => key),
    ["2026-12", "2025-12", "2024-12", "2023-12"],
  );
});

test("year summary deduplicates days and places and hides sensitive previews", () => {
  const items = memories([
    entry("2026-01-01T00:00:00", { place: "Park", media: [{ type: "image/png" }, { type: "audio/ogg" }], tags: ["day", "day"] }),
    entry("2026-01-01T23:59:59", { place: " Park", media: [{ type: "video/mp4" }], tags: ["day"] }),
    entry("2026-03-08T12:00:00", { hidden: true, media: [{ type: "image/jpeg" }], tags: ["hidden"], place: "Private" }),
  ]);
  const stats = summarize(items);
  assert.deepEqual([stats.days, stats.photos, stats.videos, stats.voices], [2, 1, 1, 1]);
  assert.deepEqual(stats.months, [2, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0]);
  assert.deepEqual(stats.places, [["Park", 2]]);
  assert.deepEqual(stats.tags, [["day", 2]]);
  assert.equal(frames(items).length, 2);
});
