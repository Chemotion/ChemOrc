import { test, expect } from "./fixtures.js";

// The Consoles page: the three console types, each its own WebSocket to
// /api/instances/<name>/console/ws, what is typed goes to the server and what
// the server sends is shown.

// answers the console sockets; `sockets` records each one's URL and what it
// received
async function mockConsoles(page, { onConnect } = {}) {
  const sockets = [];
  await page.routeWebSocket(/\/api\/instances\/testinst\/console\/ws/, (ws) => {
    const entry = { url: new URL(ws.url()), received: [], ws };
    sockets.push(entry);
    ws.onMessage((m) => entry.received.push(String(m)));
    onConnect?.(ws, entry);
  });
  return sockets;
}

const screen = (page) => page.locator(".xterm-rows").last();

test("the Shell opens first; what the server sends is shown and typing reaches the server", async ({ app }) => {
  const { page } = app;
  const sockets = await mockConsoles(page, { onConnect: (ws) => ws.send("$ ready\r\n") });
  await app.open("Consoles");
  await expect(page.getByRole("heading", { name: "Consoles of testinst" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Shell" })).toHaveAttribute("aria-pressed", "true");
  await expect(screen(page)).toContainText("Connected to Instance Console");
  await expect(screen(page)).toContainText("$ ready");
  expect(sockets).toHaveLength(1);
  expect(sockets[0].url.searchParams.get("type")).toBe("shell");
  await page.locator(".xterm-helper-textarea").last().focus();
  await page.keyboard.type("ls");
  await expect.poll(() => sockets[0].received.join("")).toContain("ls");
  expect(sockets[0].received.some((m) => /^resize:\d+,\d+$/.test(m))).toBe(true);
  expect(app.writes()).toEqual([]);
});

test("Rails Console and PostgreSQL each open their own session; the first keeps running", async ({ app }) => {
  const { page } = app;
  const sockets = await mockConsoles(page);
  await app.open("Consoles");
  await expect.poll(() => sockets.length).toBe(1);
  await page.getByRole("button", { name: "Rails Console" }).click();
  await expect(page.getByRole("button", { name: "Rails Console" })).toHaveAttribute("aria-pressed", "true");
  await expect.poll(() => sockets.length).toBe(2);
  expect(sockets[1].url.searchParams.get("type")).toBe("railsc");
  await page.getByRole("button", { name: "PostgreSQL" }).click();
  await expect.poll(() => sockets.length).toBe(3);
  expect(sockets[2].url.searchParams.get("type")).toBe("psql");
  // back to the Shell: no new connection
  await page.getByRole("button", { name: "Shell" }).click();
  await expect(page.getByRole("button", { name: "Shell" })).toHaveAttribute("aria-pressed", "true");
  expect(sockets).toHaveLength(3);
});

test("a console the server ends says the connection is closed", async ({ app }) => {
  const { page } = app;
  await mockConsoles(page, { onConnect: (ws) => ws.close({ code: 1011, reason: "container is gone" }) });
  await app.open("Consoles");
  await expect(screen(page)).toContainText("Connection Closed");
});

test("a stopped instance gets no console and says why", async ({ app }) => {
  const { page, state } = app;
  state.instanceStatus = "Exited";
  const sockets = await mockConsoles(page);
  await app.open("Consoles");
  await expect(page.getByText("Instance must be running:")).toBeVisible();
  await expect(page.getByRole("button", { name: "Shell" })).toBeDisabled();
  expect(sockets).toHaveLength(0);
});

test("the Consoles page fits the window: only the console scrolls, not the page", async ({ app }) => {
  const { page } = app;
  await mockConsoles(page, { onConnect: (ws) => ws.send("$ ready\r\n") });
  await app.open("Consoles");
  await expect(screen(page)).toContainText("$ ready");
  const region = page.locator("main.scroll-region");
  // a notice above the consoles (a warning banner, the setup notice) takes room too
  await region.evaluate((el) => {
    const notice = document.createElement("div");
    notice.style.height = "160px";
    el.prepend(notice);
  });
  await expect.poll(() => region.evaluate((el) => el.scrollHeight - el.clientHeight)).toBeLessThanOrEqual(1);
});
