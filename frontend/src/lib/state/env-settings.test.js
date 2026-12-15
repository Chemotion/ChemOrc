import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, vi } from "vitest";
import EnvSettingsForm from "../components/EnvSettingsForm.svelte";
import ConfigEditorModal from "../components/modals/ConfigEditorModal.svelte";
import { changedValues, initialDraft, choiceOptions, settingNames } from "./env-settings.svelte.js";
import { selectedInstanceStatus } from "./app-state.js";

const reply = (data, status = 200) => Promise.resolve({ ok: status < 400, status, json: () => Promise.resolve(data) });

const choices = [
  { value: "", label: "No" },
  { value: "7", label: "Within 7 days" }
];

// the answer of GET .../env-settings, as the server describes the settings
function settingsFixture() {
  return {
    groups: [
      {
        name: "accounts",
        title: "Accounts and sign-up",
        help: "Who can get an account in the ELN.",
        settings: [
          { name: "DEVISE_DISABLED_SIGN_UP", title: "People can create an account themselves", help: "On: the sign-in page has a link.", kind: "switch", on: "", off: "true", set: false, value: "", hasValue: false, enabled: true },
          { name: "DEVISE_ALLOW_UNCONFIRMED", title: "People have to confirm their e-mail address", help: "Needs working e-mail.", kind: "choice", choices, on: "", off: "", set: true, value: "5", hasValue: true, enabled: false }
        ]
      },
      {
        name: "mail",
        title: "E-mail",
        help: "The mail server.",
        testMail: true,
        settings: [
          { name: "SMTP_ADDRESS", title: "Mail server", help: "The name of the server.", kind: "text", example: "smtp.example.org", on: "", off: "", set: true, value: "smtp.example.org", hasValue: true, enabled: false },
          { name: "SMTP_PORT", title: "Port", help: "Usually 587.", kind: "number", min: 1, max: 65535, default: "25", on: "", off: "", set: false, value: "", hasValue: false, enabled: false },
          { name: "SMTP_PASSWORD", title: "Password", help: "The password of that user.", kind: "secret", on: "", off: "", set: true, value: "", hasValue: true, enabled: false },
          { name: "SMTP_DOMAIN", title: "Name the ELN gives to the server", help: "HELO.", kind: "text", example: "eln.example.org", on: "", off: "", set: true, value: "bad:name", hasValue: true, enabled: false, problem: "has to be a name only" }
        ]
      }
    ],
    managed: [{ name: "PUBLIC_URL", text: "The ELN's address." }],
    warnings: [{ name: "SMTP_PORT", text: "Something does not go together." }]
  };
}

describe("env settings helpers", () => {
  it("starts a switch as its position, a secret empty, the rest as their text", () => {
    const draft = initialDraft(settingsFixture());
    expect(draft).toMatchObject({ DEVISE_DISABLED_SIGN_UP: true, SMTP_PASSWORD: "", SMTP_ADDRESS: "smtp.example.org", SMTP_PORT: "" });
  });

  it("sends nothing when nothing changed", () => {
    const s = settingsFixture();
    expect(changedValues(s, initialDraft(s))).toEqual({});
  });

  it("sends only the changed values; a switch sends its own text", () => {
    const s = settingsFixture();
    const draft = { ...initialDraft(s), DEVISE_DISABLED_SIGN_UP: false, SMTP_PORT: "587" };
    expect(changedValues(s, draft)).toEqual({ DEVISE_DISABLED_SIGN_UP: "true", SMTP_PORT: "587" });
  });

  it("sends a secret only when typed, and an empty one to remove it", () => {
    const s = settingsFixture();
    expect(changedValues(s, { ...initialDraft(s), SMTP_PASSWORD: "pw" })).toEqual({ SMTP_PASSWORD: "pw" });
    expect(changedValues(s, initialDraft(s), { SMTP_PASSWORD: true })).toEqual({ SMTP_PASSWORD: "" });
  });

  it("keeps a value of a choice that the list does not have", () => {
    const choice = settingsFixture().groups[0].settings[1];
    expect(choiceOptions(choice).map((o) => o.label)).toEqual(["No", "Within 7 days", "As it is now: 5"]);
    expect(settingNames(settingsFixture())).toContain("SMTP_PORT");
  });
});

describe("EnvSettingsForm", () => {
  let calls;
  let saveAnswer;
  let mailAnswer;

  beforeEach(() => {
    calls = [];
    saveAnswer = () => reply({ changed: true, wasRunning: true, settings: settingsFixture() });
    mailAnswer = () => reply({ message: "The mail server accepted the e-mail to a@example.org." });
    selectedInstanceStatus.set("Up");
    globalThis.fetch = vi.fn((url, options = {}) => {
      const body = options.body ? JSON.parse(options.body) : null;
      calls.push({ url, method: options.method || "GET", body });
      if (url.endsWith("/test-mail")) return mailAnswer();
      if (options.method === "POST") return saveAnswer(body);
      return reply(settingsFixture());
    });
  });

  const show = async (props = {}) => {
    const view = render(EnvSettingsForm, { instance: "alpha", ...props });
    await screen.findByText("Accounts and sign-up");
    return view;
  };
  const posts = () => calls.filter((c) => c.method === "POST" && !c.url.endsWith("/test-mail"));

  it("shows each kind of setting with its explanation and variable name", async () => {
    await show();
    expect(screen.getByLabelText("People can create an account themselves")).toBeChecked();
    expect(screen.getByLabelText("Port")).toHaveAttribute("type", "number");
    expect(screen.getByLabelText("Port")).toHaveAttribute("placeholder", "25");
    expect(screen.getByLabelText("Port")).toHaveAttribute("max", "65535");
    expect(screen.getByLabelText("Mail server")).toHaveAttribute("placeholder", "smtp.example.org");
    expect(screen.getByLabelText("Password")).toHaveAttribute("type", "password");
    expect(screen.getByLabelText("Password")).toHaveAttribute("placeholder", "Saved; leave empty to keep it");
    expect(screen.getByLabelText("Password")).toHaveValue("");
    expect(screen.getByText("Usually 587.")).toBeInTheDocument();
    expect(screen.getByText("SMTP_PORT")).toBeInTheDocument();
    expect(screen.getByText(/Something does not go together/)).toBeInTheDocument();
    expect(screen.getByText("PUBLIC_URL")).toBeInTheDocument();
  });

  it("opens the first group and the one with a problem, not the others", async () => {
    await show();
    const groups = [...document.querySelectorAll("details")];
    expect(groups[0].open).toBe(true);
    expect(groups[1].open).toBe(true); // SMTP_DOMAIN has a problem
    expect(screen.getByText("The value now in the file has to be a name only.")).toBeInTheDocument();
  });

  it("keeps a value that is not among the choices as an option", async () => {
    await show();
    const select = screen.getByLabelText("People have to confirm their e-mail address");
    expect(select).toHaveValue("5");
    expect(screen.getByRole("option", { name: "As it is now: 5" })).toBeInTheDocument();
  });

  it("enables Save only after a change and sends only the changed values", async () => {
    const saved = vi.fn();
    await show({ onsaved: saved });
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    await fireEvent.input(screen.getByLabelText("Port"), { target: { value: "587" } });
    await fireEvent.click(screen.getByLabelText("People can create an account themselves"));
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(posts()).toHaveLength(1));
    expect(posts()[0].body).toEqual({ values: { SMTP_PORT: "587", DEVISE_DISABLED_SIGN_UP: "true" } });
    await waitFor(() => expect(saved).toHaveBeenCalledWith({ changed: true, wasRunning: true }));
  });

  it("sends a typed secret, and an empty one for Remove", async () => {
    await show();
    await fireEvent.click(screen.getByRole("button", { name: "Remove Password" }));
    expect(screen.getByLabelText("Password")).toBeDisabled();
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(posts()).toHaveLength(1));
    expect(posts()[0].body).toEqual({ values: { SMTP_PASSWORD: "" } });
  });

  it("sends a chosen option, a typed text and a typed secret", async () => {
    await show();
    await fireEvent.change(screen.getByLabelText("People have to confirm their e-mail address"), { target: { value: "7" } });
    await fireEvent.input(screen.getByLabelText("Mail server"), { target: { value: "smtp.example.com" } });
    await fireEvent.input(screen.getByLabelText("Password"), { target: { value: "new-secret" } });
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(posts()).toHaveLength(1));
    expect(posts()[0].body).toEqual({ values: { DEVISE_ALLOW_UNCONFIRMED: "7", SMTP_ADDRESS: "smtp.example.com", SMTP_PASSWORD: "new-secret" } });
  });

  it("Keep it takes a Remove back: the field is open again and nothing is sent", async () => {
    await show();
    await fireEvent.click(screen.getByRole("button", { name: "Remove Password" }));
    expect(screen.getByLabelText("Password")).toBeDisabled();
    await fireEvent.click(screen.getByRole("button", { name: "Keep it" }));
    expect(screen.getByLabelText("Password")).not.toBeDisabled();
    expect(screen.getByRole("button", { name: "Remove Password" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    expect(posts()).toHaveLength(0);
  });

  it("sends nothing for a secret left empty", async () => {
    await show();
    await fireEvent.input(screen.getByLabelText("Port"), { target: { value: "587" } });
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(posts()).toHaveLength(1));
    expect(posts()[0].body.values).not.toHaveProperty("SMTP_PASSWORD");
  });

  it("shows the server's text at the form and keeps what was typed when a save fails", async () => {
    saveAnswer = () => reply({ error: "Port (SMTP_PORT) can't be 465" }, 400);
    await show();
    await fireEvent.input(screen.getByLabelText("Port"), { target: { value: "465" } });
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText(/can't be 465/)).toBeInTheDocument();
    expect(screen.getByLabelText("Port")).toHaveValue(465);
    expect(screen.getByRole("button", { name: "Save" })).toBeEnabled();
  });

  it("sends a test e-mail with the unsaved values and says the result", async () => {
    await show();
    await fireEvent.input(screen.getByLabelText("Port"), { target: { value: "587" } });
    await fireEvent.input(screen.getByLabelText("Send it to"), { target: { value: "a@example.org" } });
    await fireEvent.click(screen.getByRole("button", { name: "Send" }));
    expect(await screen.findByRole("status", {}, { timeout: 2000 })).toHaveTextContent("accepted the e-mail to a@example.org");
    const sent = calls.find((c) => c.url.endsWith("/test-mail"));
    expect(sent.body).toEqual({ to: "a@example.org", values: { SMTP_PORT: "587" } });
    expect(posts()).toHaveLength(0);
  });

  it("says why a test e-mail failed", async () => {
    mailAnswer = () => reply({ error: "the test e-mail was not sent: the mail server refused the password" }, 422);
    await show();
    await fireEvent.input(screen.getByLabelText("Send it to"), { target: { value: "a@example.org" } });
    await fireEvent.click(screen.getByRole("button", { name: "Send" }));
    const text = await screen.findByText(/refused the password/);
    expect(text.closest('[role="alert"]')).not.toBeNull();
  });

  it("disables the test e-mail, and says why, while the instance is off", async () => {
    selectedInstanceStatus.set("Down");
    await show();
    await fireEvent.input(screen.getByLabelText("Send it to"), { target: { value: "a@example.org" } });
    expect(screen.getByRole("button", { name: "Send" })).toBeDisabled();
    expect(screen.getByText(/The instance is off/)).toBeInTheDocument();
  });
});

describe("the .env in the configuration editor", () => {
  it("lists only the variables that are not in the form", async () => {
    selectedInstanceStatus.set("Up");
    globalThis.fetch = vi.fn(() => reply(settingsFixture()));
    render(ConfigEditorModal, {
      props: {
        show: true,
        selectedInstance: "alpha",
        selectedConfigName: ".env",
        configs: [{ name: ".env", kind: "env", exists: true }],
        structuredConfigData: { SMTP_PORT: "587", MY_OWN: "x" },
        structuredSections: null
      }
    });
    await screen.findByText("Accounts and sign-up");
    expect(screen.getByRole("heading", { name: "Other variables" })).toBeInTheDocument();
    expect(screen.getByText("For variables that are not listed above")).toBeInTheDocument();
    expect(screen.getByLabelText("MY_OWN")).toBeInTheDocument();
    expect(screen.queryByLabelText("SMTP_PORT")).toBeNull(); // only the form's own field has that variable
    expect(screen.getByRole("button", { name: "Add key" })).toBeInTheDocument();
  });
});
