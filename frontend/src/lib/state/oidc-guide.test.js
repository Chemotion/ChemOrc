import "@testing-library/jest-dom";
import { render, screen, fireEvent, waitFor, within } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, vi } from "vitest";
import AskDialog from "../components/AskDialog.svelte";
import PluginsView from "../views/PluginsView.svelte";
import { createSettingsState } from "./system-settings.svelte.js";
import { canSave, describeChange } from "./oidc-guide.svelte.js";

const reply = (data, ok = true, status = 200) => Promise.resolve({ ok, status, json: () => Promise.resolve(data), text: () => Promise.resolve(JSON.stringify(data)) });

const unset = { enable: false, label: "OpenID Connect", issuer: "", clientId: "", hasSecret: false };
const saved = { enable: true, label: "Example", issuer: "https://login.example.org/realms/main", clientId: "eln", hasSecret: true };

function instance(over = {}) {
  return {
    name: "alpha",
    address: "https://eln.example.org",
    up: true,
    redirectUri: "https://eln.example.org/users/auth/openid_connect/callback",
    mailSubject: "Registration of an OpenID Connect client: eln.example.org",
    mailBody: "Hello,\n\nplease register us & ours.",
    signIn: unset,
    otherSignIns: ["shibboleth"],
    accounts: 0,
    steps: [
      { key: "address", title: "Give the instance an https address", state: "done", text: "The provider sends users back to https://eln.example.org/users/auth/openid_connect/callback." },
      { key: "register", title: "Register the ELN with the provider", state: "todo", text: "Send the people who run the provider the text below." },
      { key: "sign-in", title: "Switch the sign-in on in the ELN", state: "todo", text: "The ELN shows no OpenID Connect button yet." },
      { key: "test", title: "Try it", state: "todo", text: "This comes after the ELN shows its button." }
    ],
    ...over
  };
}

const guideOf = (...instances) => ({ instances, scopes: "openid email profile", defaultLabel: "OpenID Connect" });

describe("helpers", () => {
  it("says in words what saving changes, and never the secret", () => {
    const draft = { label: "OpenID Connect", issuer: "", clientId: "", secret: "" };
    expect(describeChange(unset, { ...draft })).toEqual(['Show the button "Login with OpenID Connect" on the start page.']);
    expect(describeChange(saved, { label: "Example", issuer: saved.issuer, clientId: "eln", secret: "" })).toEqual([]);
    expect(describeChange(saved, { label: "Other", issuer: saved.issuer, clientId: "eln", secret: "" })).toEqual(['Change the button from "Login with Example" to "Login with Other".']);
    const changes = describeChange(saved, { label: "Example", issuer: "https://other.example.org", clientId: "new", secret: "hunter2" });
    expect(changes).toEqual(["Use the provider at https://other.example.org.", "Use the client ID new.", "Replace the saved client secret."]);
    expect(changes.join(" ")).not.toContain("hunter2");
  });

  it("counts a return address that no longer fits as a change", () => {
    const current = { enable: true, label: "OpenID", issuer: "https://a", clientId: "eln", hasSecret: true, redirectUri: "https://old.example.org/cb" };
    const draft = { label: "OpenID", issuer: "https://a", clientId: "eln", secret: "" };
    expect(describeChange(current, draft, "https://old.example.org/cb")).toEqual([]);
    expect(describeChange(current, draft, "https://new.example.org/cb")).toEqual(["Send users back to https://new.example.org/cb, the instance's address now."]);
  });

  it("needs an issuer, a client ID and a secret, which may be the saved one", () => {
    expect(canSave(unset, { issuer: "https://x.example.org", clientId: "a", secret: "" })).toBe(false);
    expect(canSave(unset, { issuer: "https://x.example.org", clientId: "a", secret: "s" })).toBe(true);
    expect(canSave(saved, { issuer: "https://x.example.org", clientId: "a", secret: "" })).toBe(true);
    expect(canSave(saved, { issuer: "", clientId: "a", secret: "s" })).toBe(false);
  });
});

describe("the guide", () => {
  let state;
  let posts;
  let answers;

  beforeEach(() => {
    posts = [];
    answers = { guide: guideOf(instance()) };
    globalThis.fetch = vi.fn((url, options = {}) => {
      if (options.method === "POST") {
        posts.push({ url, body: options.body ? JSON.parse(options.body) : null });
        const hit = Object.entries(answers.post || {}).find(([suffix]) => url.endsWith(suffix));
        return hit ? hit[1]() : reply({ status: "success" });
      }
      if (url.endsWith("/api/system/sign-in/oidc")) return reply(answers.guide);
      return reply({});
    });
    state = createSettingsState({ notify: { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() } });
  });

  async function open() {
    render(AskDialog);
    render(PluginsView, { settings: state });
    await fireEvent.click(screen.getByRole("button", { name: "Set up OpenID Connect sign-in" }));
    await screen.findByRole("heading", { name: "Set up OpenID Connect sign-in" });
  }

  it("has its own section on the Plugins page and shows each step with its state in words", async () => {
    await open();
    expect(screen.getByRole("heading", { name: "Sign-in" })).toBeInTheDocument();
    const address = (await screen.findByText("Give the instance an https address")).closest("details");
    const register = screen.getByText("Register the ELN with the provider").closest("details");
    expect(within(address).getByText(/Done/)).toBeInTheDocument();
    expect(within(register).getByText(/To do/)).toBeInTheDocument();
    expect(register.open).toBe(true);
    expect(address.open).toBe(false);
  });

  it("shows the redirect URI, the scopes and the message for the provider, and copies a value", async () => {
    globalThis.navigator.clipboard = { writeText: vi.fn(() => Promise.resolve()) };
    await open();
    const register = (await screen.findByText("Register the ELN with the provider")).closest("details");
    expect(within(register).getByText("https://eln.example.org/users/auth/openid_connect/callback")).toBeInTheDocument();
    expect(within(register).getByText("openid email profile")).toBeInTheDocument();
    expect(within(register).getByRole("link", { name: "Open in e-mail program" }).getAttribute("href")).toContain("body=Hello%2C%0A%0Aplease%20register%20us%20%26%20ours.");
    await fireEvent.click(within(register).getByRole("button", { name: "Copy the redirect URI" }));
    expect(navigator.clipboard.writeText).toHaveBeenCalledWith("https://eln.example.org/users/auth/openid_connect/callback");
    await waitFor(() => expect(screen.getByText("Copied the redirect URI.")).toBeInTheDocument());
  });

  it("asks for the secret in a password field that does not autofill, and says when one is saved", async () => {
    answers.guide = guideOf(instance({ signIn: saved }));
    await open();
    const secret = await screen.findByLabelText("Client secret");
    expect(secret).toHaveAttribute("type", "password");
    expect(secret).toHaveAttribute("autocomplete", "off");
    expect(secret).toHaveValue("");
    expect(screen.getByText("A secret is stored; leave empty to keep it.")).toBeInTheDocument();
  });

  it("saves with the secret in the body, forgets it, and asks about the restart", async () => {
    answers.post = { "/sign-in/oidc": () => reply({ changed: true }) };
    await open();
    const step = (await screen.findByText("Switch the sign-in on in the ELN")).closest("details");
    expect(within(step).getByRole("button", { name: "Save" })).toBeDisabled();
    expect(within(step).getByText(/shibboleth, stay as they are/)).toBeInTheDocument();
    await fireEvent.input(within(step).getByLabelText("Issuer"), { target: { value: " https://login.example.org/realms/main " } });
    await fireEvent.input(within(step).getByLabelText("Client ID"), { target: { value: "eln" } });
    expect(within(step).getByRole("button", { name: "Save" })).toBeDisabled();
    await fireEvent.input(within(step).getByLabelText("Client secret"), { target: { value: "s3cret" } });
    await fireEvent.input(within(step).getByLabelText("Name on the button"), { target: { value: "Example" } });
    expect(within(step).getByText("Login with Example")).toBeInTheDocument();
    expect(within(step).getByText("Save the client secret.")).toBeInTheDocument();
    await fireEvent.click(within(step).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(posts.at(-1)).toEqual({ url: "/api/instances/alpha/sign-in/oidc", body: { label: "Example", issuer: "https://login.example.org/realms/main", clientId: "eln", secret: "s3cret" } }));
    const card = await screen.findByRole("dialog", { name: "Restart the Instance" });
    await fireEvent.click(within(card).getByRole("button", { name: "Cancel" }));
    expect(posts.some((p) => p.url.endsWith("/restart"))).toBe(false);
    expect(within(step).getByLabelText("Client secret")).toHaveValue("");
  });

  it("shows what the server refused, in words", async () => {
    answers.post = { "/sign-in/oidc": () => reply({ error: "the issuer has to be an https address" }, false, 400) };
    await open();
    const step = (await screen.findByText("Switch the sign-in on in the ELN")).closest("details");
    await fireEvent.input(within(step).getByLabelText("Issuer"), { target: { value: "http://login.example.org" } });
    await fireEvent.input(within(step).getByLabelText("Client ID"), { target: { value: "eln" } });
    await fireEvent.input(within(step).getByLabelText("Client secret"), { target: { value: "s3cret" } });
    await fireEvent.click(within(step).getByRole("button", { name: "Save" }));
    expect(await within(step).findByRole("alert")).toHaveTextContent("the issuer has to be an https address");
    // the form keeps what was typed, so it can be corrected
    expect(within(step).getByLabelText("Client secret")).toHaveValue("s3cret");
  });

  it("says an answer that worked but cannot be read, not a TypeError", async () => {
    const unreadable = { ok: true, status: 200, json: () => Promise.reject(new SyntaxError("Unexpected token <")), text: () => Promise.resolve("<html>") };
    answers.post = { "/sign-in/oidc": () => Promise.resolve(unreadable) };
    await open();
    const step = (await screen.findByText("Switch the sign-in on in the ELN")).closest("details");
    await fireEvent.input(within(step).getByLabelText("Issuer"), { target: { value: "https://login.example.org" } });
    await fireEvent.input(within(step).getByLabelText("Client ID"), { target: { value: "eln" } });
    await fireEvent.input(within(step).getByLabelText("Client secret"), { target: { value: "s3cret" } });
    await fireEvent.click(within(step).getByRole("button", { name: "Save" }));
    expect(await within(step).findByRole("alert")).toHaveTextContent("could not be read");
  });

  it("offers to switch off and to restart, and asks first", async () => {
    answers.guide = guideOf(
      instance({
        signIn: saved,
        steps: [
          { key: "address", title: "Give the instance an https address", state: "done", text: "." },
          { key: "register", title: "Register the ELN with the provider", state: "done", text: "." },
          { key: "sign-in", title: "Switch the sign-in on in the ELN", state: "waiting", text: "The setting is saved. Restart the instance." },
          { key: "test", title: "Try it", state: "todo", text: "." }
        ]
      })
    );
    answers.post = { "/sign-in/oidc/disable": () => reply({ changed: false }) };
    await open();
    const step = (await screen.findByText("Switch the sign-in on in the ELN")).closest("details");
    expect(within(step).getByRole("button", { name: "Restart alpha" })).toBeInTheDocument();
    await fireEvent.click(within(step).getByRole("button", { name: "Switch the sign-in off" }));
    const card = await screen.findByRole("dialog", { name: "Switch the Sign-in Off" });
    await fireEvent.click(within(card).getByRole("button", { name: "Switch Off" }));
    await waitFor(() => expect(posts.at(-1)).toEqual({ url: "/api/instances/alpha/sign-in/oidc/disable", body: null }));
  });

  it("does not offer to save while the instance is off", async () => {
    answers.guide = guideOf(instance({ up: false, signIn: saved }));
    await open();
    const step = (await screen.findByText("Switch the sign-in on in the ELN")).closest("details");
    await fireEvent.input(within(step).getByLabelText("Client ID"), { target: { value: "other" } });
    expect(within(step).getByRole("button", { name: "Save" })).toBeDisabled();
    expect(within(step).getByText("The instance is off. Turn it on to change its sign-in.")).toBeInTheDocument();
  });

  it("lists the results of the checks and the accounts that signed in", async () => {
    answers.guide = guideOf(instance({ accounts: 3 }));
    answers.post = { "/sign-in/oidc/test": () => reply({ checks: [{ title: "The provider's description", ok: true, text: "It describes itself as the ELN needs." }, { title: "The button in the ELN", ok: false, text: "the ELN shows none." }] }) };
    await open();
    await fireEvent.click(await screen.findByRole("button", { name: "Run the checks" }));
    const list = await screen.findByRole("list", { name: "Results of the checks" });
    expect(within(list).getByText("OK")).toBeInTheDocument();
    expect(within(list).getByText("Failed")).toBeInTheDocument();
    expect(screen.getByText("1 of 2 checks failed.")).toBeInTheDocument();
    expect(screen.getByText(/accounts have\s+signed in with OpenID Connect so far/)).toBeInTheDocument();
  });

  it("comes back with the state the server has", async () => {
    await open();
    await screen.findByText("Register the ELN with the provider");
    await fireEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(screen.queryByRole("heading", { name: "Set up OpenID Connect sign-in" })).not.toBeInTheDocument();
    answers.guide = guideOf(instance({ signIn: saved, steps: instance().steps.map((s) => ({ ...s, state: "done", text: "Fine." })) }));
    await fireEvent.click(screen.getByRole("button", { name: "Set up OpenID Connect sign-in" }));
    await waitFor(() => expect(screen.getAllByText(/Done/).length).toBe(4));
  });

  it("says that the list could not be read", async () => {
    globalThis.fetch = vi.fn(() => reply({ error: "no" }, false, 500));
    await open();
    expect(await screen.findByText(/The list could not be read/)).toBeInTheDocument();
  });
});
