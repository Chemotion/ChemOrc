import { describe, it, expect, vi } from "vitest";
import {
  CLIENT_LOG_PATH,
  createClientErrorReporter,
  failedCallDetails,
  installErrorListeners,
  isReportUrl,
  shouldReportStatus,
} from "./client-errors.js";

describe("shouldReportStatus", () => {
  it("skips success and the server's routine answers", () => {
    for (const status of [200, 204, 302, 401, 409, 429]) expect(shouldReportStatus(status)).toBe(false);
    for (const status of [400, 404, 500, 502]) expect(shouldReportStatus(status)).toBe(true);
  });
});

describe("createClientErrorReporter", () => {
  it("sends the report, cutting long texts", () => {
    const send = vi.fn(() => Promise.resolve());
    const { report } = createClientErrorReporter({ send });
    expect(report({ kind: "error", message: "m".repeat(5000), stack: "s".repeat(9000) })).toBe(true);
    const payload = send.mock.calls[0][0];
    expect(payload.kind).toBe("error");
    expect(payload.message.length).toBe(1000);
    expect(payload.stack.length).toBe(3000);
  });

  it("limits a loop: at most N per window, then again after it", () => {
    let t = 0;
    const send = vi.fn(() => Promise.resolve());
    const { report } = createClientErrorReporter({ send, now: () => t, maxPerWindow: 3, windowMs: 1000, repeatMs: 0 });
    for (let i = 0; i < 10; i++) report({ kind: "error", message: `e${i}` });
    expect(send).toHaveBeenCalledTimes(3);
    t = 1500;
    report({ kind: "error", message: "later" });
    expect(send).toHaveBeenCalledTimes(4);
  });

  it("skips an identical report right after the first", () => {
    let t = 0;
    const send = vi.fn(() => Promise.resolve());
    const { report } = createClientErrorReporter({ send, now: () => t });
    expect(report({ kind: "api", method: "GET", url: "/api/x", status: 500 })).toBe(true);
    expect(report({ kind: "api", method: "GET", url: "/api/x", status: 500 })).toBe(false);
    t = 10000;
    expect(report({ kind: "api", method: "GET", url: "/api/x", status: 500 })).toBe(true);
  });

  it("never throws or loops when the report itself fails", async () => {
    const send = vi.fn(() => Promise.reject(new Error("server gone")));
    const { report } = createClientErrorReporter({ send });
    expect(report({ kind: "error", message: "a" })).toBe(true);
    await Promise.resolve();
    const throwing = createClientErrorReporter({ send: () => { throw new Error("sync failure"); } });
    expect(throwing.report({ kind: "error", message: "b" })).toBe(false);
    expect(send).toHaveBeenCalledTimes(1); // no retry
  });

  it("does not report an error raised while it reports", () => {
    let inner;
    const send = vi.fn(() => {
      inner = reporter.report({ kind: "error", message: "inside" });
      return Promise.resolve();
    });
    const reporter = createClientErrorReporter({ send });
    reporter.report({ kind: "error", message: "outside" });
    expect(inner).toBe(false);
    expect(send).toHaveBeenCalledTimes(1);
  });
});

describe("failedCallDetails and isReportUrl", () => {
  it("carries the server's reference", () => {
    const res = { status: 500, statusText: "Internal Server Error", headers: new Headers({ "X-Chemorc-Ref": "1a2b3c4d/5e6f7a" }) };
    expect(failedCallDetails({ method: "POST", url: "/api/x", res })).toMatchObject({ kind: "api", status: 500, ref: "1a2b3c4d/5e6f7a" });
    expect(failedCallDetails({ method: "GET", url: "/api/x", error: new Error("Failed to fetch") })).toMatchObject({ kind: "network", message: "Failed to fetch" });
  });

  it("recognises the report's own URL, so it is never reported itself", () => {
    expect(isReportUrl("http://localhost:4000" + CLIENT_LOG_PATH)).toBe(true);
    expect(isReportUrl("/api/instances")).toBe(false);
  });
});

describe("installErrorListeners", () => {
  it("reports uncaught errors and rejections, skips resource errors, and can be removed", () => {
    const report = vi.fn();
    const off = installErrorListeners(window, report);
    window.dispatchEvent(new ErrorEvent("error", { message: "boom", error: new Error("boom") }));
    const rejection = new Event("unhandledrejection");
    rejection.reason = new Error("rejected");
    window.dispatchEvent(rejection);
    const img = document.createElement("img");
    img.dispatchEvent(new Event("error"));
    expect(report).toHaveBeenCalledTimes(2);
    expect(report.mock.calls[0][0]).toMatchObject({ kind: "error", message: "boom" });
    expect(report.mock.calls[1][0]).toMatchObject({ kind: "rejection", message: "rejected" });
    off();
    window.dispatchEvent(new ErrorEvent("error", { message: "after" }));
    expect(report).toHaveBeenCalledTimes(2);
  });
});
