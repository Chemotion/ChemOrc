import "@testing-library/jest-dom";
import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import AlertsCard from "./AlertsCard.svelte";
import { createAlertsState } from "../state/alerts.svelte.js";
import { ask } from "../state/ask.svelte.js";

vi.mock("../state/ask.svelte.js", () => ({ ask: vi.fn(async () => true) }));

const reply = (data, status = 200) => Promise.resolve({ ok: status < 300, status, json: () => Promise.resolve(data) });
const off = { mail: null, hasPassword: false, webhook: false, webhookHost: "", airgapped: false };
const mailOn = { ...off, mail: { to: ["a@example.org", "b@example.org"], from: "orc@example.org", host: "smtp.example.org", port: 2525, security: "starttls", username: "orc" }, hasPassword: true };

describe("the alerts card", () => {
  let status;
  let requests;
  let notify;
  let answers;
  let sources;
  const show = async () => {
    render(AlertsCard, { alerts: createAlertsState({ notify }) });
    await screen.findByLabelText("Mail server");
  };
  beforeEach(() => {
    status = off;
    sources = [];
    requests = [];
    answers = {};
    notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn(), setCredentials: vi.fn() };
    ask.mockClear().mockResolvedValue(true);
    vi.stubGlobal("fetch", vi.fn((url, options = {}) => {
      const path = url.replace("/api/system/alerts", "");
      if (options.method === "POST") requests.push([path, JSON.parse(options.body)]);
      return answers[path] ? answers[path]() : reply({ status, sources, credentials: { unsaved: true } });
    }));
  });
  afterEach(() => vi.unstubAllGlobals());

  it("is off at first, and offers no test and nothing to stop", async () => {
    await show();
    expect(screen.getByText("Off")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Test Alert|Stop/ })).not.toBeInTheDocument();
  });

  it("saves the e-mail settings; the port follows the encryption, and the credentials notice hears of it", async () => {
    await show();
    await fireEvent.input(screen.getByLabelText(/Send to/), { target: { value: "a@example.org" } });
    await fireEvent.input(screen.getByLabelText("Sender"), { target: { value: "orc@example.org" } });
    await fireEvent.input(screen.getByLabelText("Mail server"), { target: { value: "smtp.example.org" } });
    await fireEvent.change(screen.getByLabelText("Encryption"), { target: { value: "tls" } });
    expect(screen.getByLabelText("Port")).toHaveValue(465);
    status = mailOn;
    await fireEvent.click(screen.getByRole("button", { name: "Save E-mail Settings" }));
    await waitFor(() => expect(notify.setSuccess).toHaveBeenCalledWith(expect.stringContaining("by e-mail")));
    expect(requests[0]).toEqual(["/mail", expect.objectContaining({ to: "a@example.org", host: "smtp.example.org", port: 465, security: "tls", password: "" })]);
    expect(notify.setCredentials).toHaveBeenCalledWith({ unsaved: true });
    expect(screen.getByText("On")).toBeInTheDocument();
  });

  it("shows stored settings without the password, and keeps a port of one's own", async () => {
    status = mailOn;
    await show();
    expect(screen.getByLabelText(/Send to/)).toHaveValue("a@example.org, b@example.org");
    expect(screen.getByLabelText("Password")).toHaveValue("");
    expect(screen.getByLabelText("Password")).toHaveAttribute("placeholder", expect.stringContaining("keep it"));
    await fireEvent.change(screen.getByLabelText("Encryption"), { target: { value: "tls" } });
    expect(screen.getByLabelText("Port")).toHaveValue(2525);
  });

  it("says why a test alert was not delivered", async () => {
    status = mailOn;
    answers["/test"] = () => reply({ sent: [], problem: "mail: refused the password", dryRun: false });
    await show();
    await fireEvent.click(screen.getByRole("button", { name: "Send a Test Alert" }));
    await waitFor(() => expect(notify.setError).toHaveBeenCalledWith(expect.stringContaining("refused the password")));
  });

  it("asks before it stops the webhook, and does nothing on a no", async () => {
    status = { ...off, webhook: true, webhookHost: "chat.example.org" };
    await show();
    expect(screen.getByText("chat.example.org")).toBeInTheDocument();
    ask.mockResolvedValueOnce(false);
    await fireEvent.click(screen.getByRole("button", { name: "Stop Webhook Alerts" }));
    await waitFor(() => expect(ask).toHaveBeenCalled());
    expect(requests).toEqual([]);
    await fireEvent.click(screen.getByRole("button", { name: "Stop Webhook Alerts" }));
    await waitFor(() => expect(requests).toEqual([["/remove", { way: "webhook" }]]));
  });

  const eln = (instance, host) => ({ instance, mail: { to: [], from: "eln@example.org", host, port: 2525, security: "starttls", username: "eln" }, hasPassword: true });

  it("fills in an ELN's e-mail settings on request, to be changed, and names it for the password", async () => {
    sources = [eln("main", "smtp.example.org")];
    await show();
    expect(screen.getByLabelText("Mail server")).toHaveValue("");
    await fireEvent.input(screen.getByLabelText(/Send to/), { target: { value: "a@example.org" } });
    await fireEvent.click(screen.getByRole("button", { name: "Use the E-mail Settings of main" }));
    expect(screen.getByLabelText(/Send to/)).toHaveValue("a@example.org");
    expect(screen.getByLabelText("Mail server")).toHaveValue("smtp.example.org");
    expect(screen.getByLabelText("Port")).toHaveValue(2525);
    expect(screen.getByLabelText("Password")).toHaveAttribute("placeholder", "Leave empty to use the one of main");
    await fireEvent.input(screen.getByLabelText("Sender"), { target: { value: "orc@example.org" } });
    expect(requests).toEqual([]);
    await fireEvent.click(screen.getByRole("button", { name: "Save E-mail Settings" }));
    await waitFor(() => expect(requests).toHaveLength(1));
    expect(requests[0][1]).toEqual(expect.objectContaining({ from: "orc@example.org", host: "smtp.example.org", username: "eln", password: "", passwordFrom: "main" }));
  });

  it("doesn't promise the ELN's password for another server, and lets one choose the ELN", async () => {
    sources = [eln("lab", "lab.example.org"), eln("main", "smtp.example.org")];
    await show();
    await fireEvent.change(screen.getByLabelText("ELN whose e-mail settings to use"), { target: { value: "main" } });
    await fireEvent.click(screen.getByRole("button", { name: "Use the E-mail Settings of main" }));
    expect(screen.getByLabelText("Mail server")).toHaveValue("smtp.example.org");
    await fireEvent.input(screen.getByLabelText("Mail server"), { target: { value: "other.example.org" } });
    expect(screen.getByLabelText("Password")).toHaveAttribute("placeholder", "");
  });

  it("drops the sign-in when there is no encryption, whose fields are hidden", async () => {
    status = mailOn;
    await show();
    await fireEvent.change(screen.getByLabelText("Encryption"), { target: { value: "none" } });
    await fireEvent.click(screen.getByRole("button", { name: "Save E-mail Settings" }));
    await waitFor(() => expect(requests).toHaveLength(1));
    expect(requests[0][1]).toEqual(expect.objectContaining({ security: "none", username: "", password: "", passwordFrom: "" }));
  });

  it("says when a test alert reached only some", async () => {
    status = mailOn;
    answers["/test"] = () => reply({ sent: ["mail"], problem: "mail: refused the recipient b@example.org", dryRun: false });
    await show();
    await fireEvent.click(screen.getByRole("button", { name: "Send a Test Alert" }));
    await waitFor(() => expect(notify.setError).toHaveBeenCalledWith(expect.stringContaining("not delivered everywhere: mail")));
  });

  it("offers nothing when no ELN sends e-mails", async () => {
    await show();
    expect(screen.queryByRole("button", { name: /Use the E-mail Settings/ })).not.toBeInTheDocument();
  });

  it("says that an air-gapped installation sends none", async () => {
    status = { ...mailOn, airgapped: true };
    await show();
    expect(screen.getByTestId("alerts-airgapped")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Send a Test Alert" })).toBeDisabled();
  });

  it("reads again what an ELN has now, and keeps what is typed and not saved", async () => {
    const alerts = createAlertsState({ notify });
    render(AlertsCard, { alerts });
    await screen.findByLabelText("Mail server");
    sources = [eln("main", "mail.example.org")];
    await alerts.fetchStatus();
    expect(await screen.findByRole("button", { name: "Use the E-mail Settings of main" })).toBeInTheDocument();
    await fireEvent.input(screen.getByLabelText(/Send to/), { target: { value: "me@example.org" } });
    await fireEvent.input(screen.getByLabelText(/Address/), { target: { value: "https://chat.example.org/x" } });
    await alerts.fetchStatus();
    expect(screen.getByLabelText(/Send to/)).toHaveValue("me@example.org");
    expect(screen.getByLabelText(/Address/)).toHaveValue("https://chat.example.org/x");
    status = { ...off, webhook: true, webhookHost: "chat.example.org" };
    await fireEvent.click(screen.getByRole("button", { name: "Save Webhook" }));
    await waitFor(() => expect(screen.getByLabelText(/New address/)).toHaveValue(""));
    expect(screen.getByLabelText(/Send to/)).toHaveValue("me@example.org");
  });
});
