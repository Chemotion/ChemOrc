import { describe, it, expect } from "vitest";
import { joinSnapshots, joinArchives } from "./backup-join.js";

const here = (stamp, over = {}) => ({ timestampStr: stamp, time: `2026-12-${stamp}T02:00:00Z`, full: true, keep: true, reason: "kept here", where: "both", ...over });
const there = (stamp, over = {}) => ({ id: "id" + stamp, stamp, time: `2026-12-${stamp}T02:00:00Z`, full: true, keep: true, reason: "kept there", where: "both", ...over });
const archive = (id, key, day, over = {}) => ({ id, key, time: `2026-12-${day}T03:00:00Z`, hostname: "h", keep: true, reason: "newest", where: "both", ...over });

describe("joinSnapshots", () => {
  it("makes one row of a set here and there, newest first, and keeps the others apart", () => {
    const rows = joinSnapshots([here("11", { where: "unsent" }), here("10")], [there("10"), there("09", { where: "there" })]);
    expect(rows.map((r) => [r.stamp, r.where])).toEqual([["11", "unsent"], ["10", "both"], ["09", "there"]]);
    expect(rows[1].local).toBeTruthy();
    expect(rows[1].remote.id).toBe("id10");
    expect(rows[2].local).toBeNull();
  });

  it("says only what is known while the other side is not read or failed", () => {
    const rows = joinSnapshots([here("11", { where: "" }), here("10"), here("09", { where: "here" })], null);
    expect(rows.map((r) => r.where)).toEqual(["unknown", "both", "here"]);
    const remoteOnly = joinSnapshots(null, [there("10"), there("09", { where: "there" })]);
    expect(remoteOnly.map((r) => r.where)).toEqual(["both", "there"]);
    expect(joinSnapshots(null, null)).toEqual([]);
  });

  it("keeps the verdicts of the two places apart", () => {
    const [row] = joinSnapshots([here("10", { keep: false, reason: "past 7 days" })], [there("10")]);
    expect(row.goes).toEqual([{ place: "local", reason: "past 7 days" }]);
    expect(row.stays).toEqual([{ place: "remote", reason: "kept there" }]);
    const [both] = joinSnapshots([here("10", { keep: false, reason: "a" })], [there("10", { keep: false, full: false, reason: "b" })]);
    expect(both.goes).toEqual([{ place: "local", reason: "a" }, { place: "remote", reason: "not complete" }]);
  });

  it("knows where the set can be restored from, and that a key is missing", () => {
    const [row] = joinSnapshots([here("10", { full: false, encrypted: true, keyId: "k", keyPresent: false })], [there("10")]);
    expect([row.fullHere, row.fullThere, row.keyMissing, row.keyId]).toEqual([false, true, true, "k"]);
  });
});

describe("joinArchives", () => {
  it("joins an archive with its copy by the key, though the copy has another ID", () => {
    const rows = joinArchives([archive("aaa", "h@1", "10"), archive("bbb", "h@2", "09", { where: "unsent" })], [archive("zzz", "h@1", "10")]);
    expect(rows.map((r) => [r.id, r.where, r.remote && r.remote.id])).toEqual([["aaa", "both", "zzz"], ["bbb", "unsent", null]]);
  });

  it("puts the verdict of an archive kept only at the remote place at that place", () => {
    const [row] = joinArchives([archive("aaa", "h@1", "10", { where: "there", keep: false, reason: "old" })], null);
    expect(row.where).toBe("there");
    expect(row.goes).toEqual([{ place: "remote", reason: "old" }]);
  });
});
