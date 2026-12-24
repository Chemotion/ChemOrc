import { render } from "@testing-library/svelte";
import { tick } from "svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";

// xterm needs a canvas jsdom doesn't have; the test is about the websocket
vi.mock("xterm", () => ({
  Terminal: class {
    constructor() {
      this.cols = 80;
      this.rows = 24;
      this.written = [];
      this.disposed = false;
    }
    loadAddon() {}
    open() {}
    write(s) {
      this.written.push(s);
    }
    onData() {}
    dispose() {
      this.disposed = true;
    }
  }
}));
vi.mock("xterm-addon-fit", () => ({ FitAddon: class { fit() {} } }));

import TerminalView from "./TerminalView.svelte";
import { selectedInstance, selectedInstanceStatus, instances } from "../state/app-state.js";

class FakeSocket {
  static OPEN = 1;
  static all = [];
  constructor(url) {
    this.url = url;
    this.readyState = 0;
    this.closed = false;
    FakeSocket.all.push(this);
  }
  send() {}
  close() {
    this.closed = true;
    this.readyState = 3;
    if (this.onclose) this.onclose();
  }
}

describe("TerminalView", () => {
  let origWebSocket;
  beforeEach(() => {
    origWebSocket = globalThis.WebSocket;
    globalThis.WebSocket = FakeSocket;
    FakeSocket.all = [];
    instances.set(["testinst", "other"]);
    selectedInstance.set("testinst");
    selectedInstanceStatus.set("Up");
  });
  afterEach(() => {
    globalThis.WebSocket = origWebSocket;
  });

  it("starts one console per instance and type, only while shown, and keeps the earlier ones", async () => {
    const { rerender, unmount } = render(TerminalView, { visible: false });
    await tick();
    expect(FakeSocket.all).toHaveLength(0);
    await rerender({ visible: true });
    await tick();
    expect(FakeSocket.all).toHaveLength(1);
    await rerender({ activeConsoleType: "psql" });
    await tick();
    expect(FakeSocket.all).toHaveLength(2);
    await rerender({ activeConsoleType: "shell" });
    selectedInstance.set("other");
    await tick();
    expect(FakeSocket.all).toHaveLength(3);
    selectedInstance.set("testinst");
    await tick();
    expect(FakeSocket.all).toHaveLength(3);
    expect(FakeSocket.all.every((s) => !s.closed)).toBe(true);
    unmount();
  });

  it("closes its consoles when logged out", async () => {
    const { rerender, unmount } = render(TerminalView, { visible: true, loggedOut: false });
    await tick();
    expect(FakeSocket.all.length).toBe(1);
    await rerender({ visible: true, loggedOut: true });
    await tick();
    expect(FakeSocket.all.every((s) => s.closed)).toBe(true);
    unmount();
  });

  it("keeps its consoles while the status is only unknown (a switch or refresh)", async () => {
    const { unmount } = render(TerminalView, { visible: true });
    await tick();
    selectedInstanceStatus.set("Unknown");
    await tick();
    expect(FakeSocket.all.every((s) => !s.closed)).toBe(true);
    selectedInstanceStatus.set("Exited");
    await tick();
    expect(FakeSocket.all.some((s) => s.closed)).toBe(true);
    unmount();
  });

  it("closes the consoles of an instance that was removed", async () => {
    const { unmount } = render(TerminalView, { visible: true });
    await tick();
    expect(FakeSocket.all.length).toBe(1);
    instances.set(["other"]);
    await tick();
    expect(FakeSocket.all.every((s) => s.closed)).toBe(true);
    unmount();
  });
});
