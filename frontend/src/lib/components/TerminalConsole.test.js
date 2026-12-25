import { tick } from "svelte";
import { render, fireEvent } from "@testing-library/svelte";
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

import TerminalConsole from "./TerminalConsole.svelte";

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

describe("TerminalConsole", () => {
  let origWebSocket;
  beforeEach(() => {
    origWebSocket = globalThis.WebSocket;
    globalThis.WebSocket = FakeSocket;
    FakeSocket.all = [];
  });
  afterEach(() => {
    globalThis.WebSocket = origWebSocket;
  });

  it("opens one console and reconnects when the console type changes", async () => {
    const { rerender, unmount } = render(TerminalConsole, {
      selectedInstance: "testinst",
      activeConsoleType: "shell"
    });
    expect(FakeSocket.all).toHaveLength(1);
    expect(FakeSocket.all[0].url).toContain("/api/instances/testinst/console/ws?type=shell");

    await rerender({ selectedInstance: "testinst", activeConsoleType: "psql" });
    expect(FakeSocket.all).toHaveLength(2);
    expect(FakeSocket.all[0].closed).toBe(true);
    expect(FakeSocket.all[1].url).toContain("type=psql");
    expect(FakeSocket.all[1].closed).toBe(false);

    unmount();
    expect(FakeSocket.all[1].closed).toBe(true);
  });

  // what the server sends: 1000 "console ended" when the process exited,
  // 1001 when chemOrc shuts down
  const serverCloses = (socket, code, reason) => {
    socket.readyState = 3;
    socket.onclose({ code, reason });
  };

  it("starts a fresh console after the user exits one", async () => {
    vi.useFakeTimers();
    try {
      render(TerminalConsole, { selectedInstance: "testinst", activeConsoleType: "shell" });
      FakeSocket.all[0].onopen();
      vi.advanceTimersByTime(5000);
      serverCloses(FakeSocket.all[0], 1000, "console ended");
      expect(FakeSocket.all).toHaveLength(2);
      expect(FakeSocket.all[1].url).toContain("type=shell");
    } finally {
      vi.useRealTimers();
    }
  });

  it("doesn't restart a console that ends as soon as it starts", async () => {
    render(TerminalConsole, { selectedInstance: "testinst", activeConsoleType: "shell" });
    FakeSocket.all[0].onopen();
    serverCloses(FakeSocket.all[0], 1000, "console ended");
    expect(FakeSocket.all).toHaveLength(1);
  });

  it("says so when chemOrc shut the console down, and doesn't reconnect", async () => {
    vi.useFakeTimers();
    try {
      render(TerminalConsole, { selectedInstance: "testinst", activeConsoleType: "shell" });
      FakeSocket.all[0].onopen();
      vi.advanceTimersByTime(5000);
      serverCloses(FakeSocket.all[0], 1001, "chemOrc is shutting down");
      expect(FakeSocket.all).toHaveLength(1);
    } finally {
      vi.useRealTimers();
    }
  });

  it("keeps its console while hidden", async () => {
    const { rerender } = render(TerminalConsole, { selectedInstance: "testinst", activeConsoleType: "shell", visible: true });
    await rerender({ selectedInstance: "testinst", activeConsoleType: "shell", visible: false });
    await rerender({ selectedInstance: "testinst", activeConsoleType: "shell", visible: true });
    expect(FakeSocket.all).toHaveLength(1);
    expect(FakeSocket.all[0].closed).toBe(false);
  });

  it("offers to connect again once the connection is closed for good", async () => {
    const { getByRole, queryByRole } = render(TerminalConsole, { selectedInstance: "testinst", activeConsoleType: "shell" });
    FakeSocket.all[0].onopen();
    expect(queryByRole("button", { name: "Reconnect" })).toBeNull();
    serverCloses(FakeSocket.all[0], 1006, "");
    await tick();
    await fireEvent.click(getByRole("button", { name: "Reconnect" }));
    expect(FakeSocket.all).toHaveLength(2);
    expect(queryByRole("button", { name: "Reconnect" })).toBeNull();
  });
});
