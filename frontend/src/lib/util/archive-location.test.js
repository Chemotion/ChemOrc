import "@testing-library/jest-dom";
import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import BackupsView from "../views/BackupsView.svelte";
import { createBackupsState } from "../state/backups.svelte.js";
import { backendOf, createArchiveLocationController, describePlace, keyFileHint, requestBody, schemeOf, variableFields, newLocationState, clearSecrets } from "./archive-location.js";
import { selectedInstance } from "../state/app-state.js";
import { ask } from "../state/ask.svelte.js";

vi.mock("../state/ask.svelte.js", () => ({ ask: vi.fn(async () => true), askText: vi.fn(async () => "") }));


const BACKENDS = [
  {
    scheme: "s3",
    title: "S3 storage",
    example: "s3:https://s3.example.org/bucket/eln",
    variables: [
      { name: "AWS_ACCESS_KEY_ID", label: "Access key", required: true },
      { name: "AWS_SECRET_ACCESS_KEY", label: "Secret key", secret: true, required: true }
    ]
  },
  { scheme: "sftp", title: "SFTP server", example: "sftp://u@h//x", keyFile: "The private SSH key", keyFileRequired: true, variables: [] }
];
const folderPlace = (extra = {}) => ({ location: "", folder: "/work/inst/archive", set: [], hasKeyFile: false, backends: BACKENDS, folderArchives: false, ...extra });
const s3Place = (extra = {}) => folderPlace({ location: "s3:https://s3.example.org/bucket/eln", set: ["AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY"], ...extra });

describe("archive location helpers", () => {
  it("names the storage of a location and the place in words", () => {
    expect(schemeOf("s3:https://h/b")).toBe("s3");
    expect(schemeOf("")).toBe("");
    expect(describePlace(folderPlace())).toBe("In the instance's folder");
    expect(describePlace(s3Place())).toBe("s3:https://s3.example.org/bucket/eln");
    expect(backendOf(folderPlace(), "sftp").title).toBe("SFTP server");
    expect(backendOf(folderPlace(), "nope")).toBeNull();
  });

  it("makes a field of every setting, with the stored ones marked only for the same storage", () => {
    const fields = variableFields(s3Place(), "s3");
    expect(fields.map((f) => [f.name, f.secret, f.placeholder])).toEqual([
      ["AWS_ACCESS_KEY_ID", false, "Stored; leave empty to keep it"],
      ["AWS_SECRET_ACCESS_KEY", true, "Stored; leave empty to keep it"]
    ]);
    expect(variableFields(folderPlace(), "s3").every((f) => f.placeholder === "")).toBe(true);
    expect(variableFields(s3Place(), "sftp")).toEqual([]);
    expect(keyFileHint(s3Place({ hasKeyFile: true }), "s3")).toBe("Stored; leave empty to keep it");
    expect(keyFileHint(s3Place({ hasKeyFile: true }), "sftp")).toBe("");
  });

  it("sends only what was typed, and clears it", () => {
    const state = newLocationState();
    state.location = " s3:https://h/b ";
    state.variables = { AWS_ACCESS_KEY_ID: " id ", AWS_SECRET_ACCESS_KEY: "" };
    state.password = "pw";
    expect(requestBody(state)).toEqual({ location: "s3:https://h/b", variables: { AWS_ACCESS_KEY_ID: "id" }, keyFile: "", password: "pw" });
    expect(requestBody(state, true).takeOver).toBe(true);
    clearSecrets(state);
    expect(state.variables).toEqual({});
    expect(state.password).toBe("");
  });
});

const reply = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));

describe("the place of the archives on the Backups page", () => {
  const orig = globalThis.fetch;
  let place;
  let calls;
  let respond; // per test: (method, suffix, body) -> Response promise or undefined
  let changed;
  let listReads;
  let notify;

  function setup() {
    const backups = createBackupsState({
      backendUrl: "",
      notify,
      getSelectedInstance: () => "inst",
      getCurrentPage: () => "instance",
      onArchiveLocationChanged: async () => {
        changed++;
      }
    });
    render(BackupsView, { backups, onOpenRestoreBackupModal() {}, onExecuteRestoreArchive() {} });
    return backups;
  }

  beforeEach(() => {
    selectedInstance.set("inst");
    place = folderPlace();
    calls = [];
    changed = 0;
    listReads = 0;
    respond = () => undefined;
    notify = { setLoading() {}, setError: vi.fn(), setSuccess: vi.fn() };
    globalThis.fetch = vi.fn((url, options = {}) => {
      const method = options.method || "GET";
      const body = options.body ? JSON.parse(options.body) : undefined;
      const m = /\/backups\/location(\/test)?$/.exec(url);
      if (!m) {
        if (url.includes("/backups?type=")) listReads++;
        return reply([]);
      }
      calls.push({ method, suffix: m[1] || "", body });
      return respond(method, m[1] || "", body) || reply(place);
    });
  });
  afterEach(() => (globalThis.fetch = orig));

  async function open(backups) {
    await backups.archiveLocation.fetchPlace();
    await fireEvent.click(await screen.findByRole("button", { name: "Change" }));
  }

  it("shows Loading… while it runs, then the folder", async () => {
    let resolve;
    globalThis.fetch = vi.fn(() => new Promise((r) => (resolve = r)));
    const backups = setup();
    const p = backups.archiveLocation.fetchPlace();
    expect(await screen.findByText("Loading…")).toBeInTheDocument();
    resolve(new Response(JSON.stringify(folderPlace({ folderArchives: true })), { status: 200 }));
    await p;
    expect(await screen.findByText("In the instance's folder")).toBeInTheDocument();
    expect(screen.getByText(/Older archives are still in/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /instance's folder again/ })).toBeNull();
  });

  it("offers to repair a stored place that can't be read", async () => {
    place = folderPlace({ problem: "archive-location.json can't be read" });
    const backups = setup();
    await backups.archiveLocation.fetchPlace();
    expect(await screen.findByText("archive-location.json can't be read")).toBeInTheDocument();
    expect(screen.queryByText("In the instance's folder")).toBeNull();
    expect(screen.getByRole("button", { name: "Change" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /instance's folder again/ })).toBeInTheDocument();
  });

  it("drops an answer that comes after another instance was chosen", async () => {
    let current = "a";
    let resolve;
    globalThis.fetch = vi.fn(() => new Promise((r) => (resolve = r)));
    const state = newLocationState();
    state.place = folderPlace();
    const notify = { setError: vi.fn(), setSuccess: vi.fn() };
    const c = createArchiveLocationController({ backendUrl: "", getInstance: () => current, notify, state });
    c.openForm();
    state.location = "s3:https://h/b";
    const saved = c.save();
    current = "b";
    resolve(new Response(JSON.stringify({ place: folderPlace({ location: "s3:https://h/b" }) }), { status: 200 }));
    expect(await saved).toBe(false);
    expect(state.place.location).toBe("");
    expect(notify.setSuccess).not.toHaveBeenCalled();
  });

  it("says it failed, with the error, and tries again", async () => {
    respond = () => reply({ error: "no luck" }, 500);
    const backups = setup();
    await backups.archiveLocation.fetchPlace();
    expect(await screen.findByText(/The place of the archives could not be loaded\. no luck/)).toBeInTheDocument();
    respond = () => undefined;
    await fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("In the instance's folder")).toBeInTheDocument();
  });

  it("builds the form from the storages: example, password fields, key file", async () => {
    const backups = setup();
    await open(backups);
    expect(screen.getByLabelText("Location")).toHaveAttribute("placeholder", BACKENDS[0].example);
    expect(screen.getByLabelText(/Access key/)).toHaveAttribute("type", "text");
    const secret = screen.getByLabelText(/Secret key/);
    expect(secret).toHaveAttribute("type", "password");
    expect(secret).toHaveAttribute("autocomplete", "new-password");
    expect(screen.getByLabelText("Password of the archives there")).toHaveAttribute("type", "password");
    expect(screen.getByText("Only if the location already holds archives.")).toBeInTheDocument();
    expect(screen.queryByLabelText("The private SSH key")).toBeNull();

    await fireEvent.change(screen.getByLabelText("Storage"), { target: { value: "sftp" } });
    expect(screen.getByLabelText("The private SSH key").tagName).toBe("TEXTAREA");
    expect(screen.getByLabelText("Location")).toHaveAttribute("placeholder", BACKENDS[1].example);
    expect(screen.queryByLabelText(/Secret key/)).toBeNull();
  });

  it("tests inside the form, and changes nothing", async () => {
    respond = (method, suffix) => (suffix === "/test" ? reply({ exists: false, archives: 0, others: [], message: "The location answers." }) : undefined);
    const backups = setup();
    await open(backups);
    await fireEvent.input(screen.getByLabelText("Location"), { target: { value: "s3:https://h/b" } });
    await fireEvent.input(screen.getByLabelText(/Access key/), { target: { value: "id" } });
    await fireEvent.click(screen.getByRole("button", { name: "Test connection" }));
    expect(await screen.findByText("The location answers.")).toBeInTheDocument();
    expect(calls.at(-1)).toEqual({ method: "POST", suffix: "/test", body: { location: "s3:https://h/b", variables: { AWS_ACCESS_KEY_ID: "id" }, keyFile: "", password: "" } });
    expect(changed).toBe(0);

    respond = () => reply({ error: "s3:https://h/b can't be used: access denied" }, 400);
    await fireEvent.click(screen.getByRole("button", { name: "Test connection" }));
    expect(await screen.findByText(/access denied/)).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent("access denied");
  });

  it("asks for the password of archives that are there already", async () => {
    respond = (method, suffix) => (suffix === "/test" ? reply({ error: "there are archives there already", needsPassword: true }, 400) : undefined);
    const backups = setup();
    await open(backups);
    await fireEvent.input(screen.getByLabelText("Location"), { target: { value: "s3:https://h/b" } });
    await fireEvent.click(screen.getByRole("button", { name: "Test connection" }));
    expect(await screen.findByText("There are archives there already. Give their password.")).toBeInTheDocument();
    expect(screen.getByLabelText("Password of the archives there")).toBeInTheDocument();
    respond = (method, suffix) => (suffix === "/test" ? reply({ message: "The location answers." }) : undefined);
    await fireEvent.click(screen.getByRole("button", { name: "Test connection" }));
    await screen.findByText("The location answers.");
    expect(screen.queryByText("There are archives there already. Give their password.")).toBeNull();
  });

  it("keeps a stored secret when the field is empty, and says so", async () => {
    place = s3Place();
    const backups = setup();
    await open(backups);
    expect(screen.getByLabelText(/Secret key/)).toHaveAttribute("placeholder", "Stored; leave empty to keep it");
    expect(screen.getByLabelText("Location")).toHaveValue(place.location);
    await fireEvent.change(screen.getByLabelText("Storage"), { target: { value: "sftp" } });
    await fireEvent.change(screen.getByLabelText("Storage"), { target: { value: "s3" } });
    expect(screen.getByLabelText(/Secret key/)).toHaveAttribute("placeholder", "Stored; leave empty to keep it");
  });

  it("asks before it takes archives of another instance, then saves, reloads and clears the secrets", async () => {
    const saved = s3Place();
    respond = (method, suffix, body) => {
      if (method !== "POST" || suffix) return undefined;
      return body.takeOver
        ? reply({ place: saved, check: { exists: true, archives: 2, others: ["other"], message: "ok" } })
        : reply({ error: "the location holds the archives of another instance", confirm: "takeOver", others: ["other"] }, 409);
    };
    const backups = setup();
    await open(backups);
    await fireEvent.input(screen.getByLabelText("Location"), { target: { value: saved.location } });
    await fireEvent.input(screen.getByLabelText(/Secret key/), { target: { value: "top-secret" } });
    await fireEvent.input(screen.getByLabelText("Password of the archives there"), { target: { value: "archive-pw" } });
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText(/belong to other/)).toBeInTheDocument();
    expect(backups.archiveLocation.state.place.location).toBe("");
    expect(changed).toBe(0);

    await fireEvent.click(screen.getByRole("button", { name: "Use them as this instance's" }));
    await waitFor(() => expect(changed).toBe(1));
    expect(calls.at(-1).body).toMatchObject({ takeOver: true, password: "archive-pw", variables: { AWS_SECRET_ACCESS_KEY: "top-secret" } });
    expect(notify.setSuccess).toHaveBeenCalled();
    // the list of archives was read again, the form is closed, nothing typed is left
    expect(listReads).toBe(1);
    expect(screen.queryByLabelText("Location")).toBeNull();
    const state = backups.archiveLocation.state;
    expect(state.open).toBe(false);
    expect([state.password, state.keyFile, JSON.stringify(state.variables)]).toEqual(["", "", "{}"]);
    expect(await screen.findByText(saved.location)).toBeInTheDocument();
  });

  it("clears what was typed when the form is closed", async () => {
    const backups = setup();
    await open(backups);
    await fireEvent.input(screen.getByLabelText("Password of the archives there"), { target: { value: "archive-pw" } });
    await fireEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(backups.archiveLocation.state.password).toBe("");
    await fireEvent.click(screen.getByRole("button", { name: "Change" }));
    expect(screen.getByLabelText("Password of the archives there")).toHaveValue("");
  });

  it("goes back to the folder only after the confirmation", async () => {
    place = s3Place();
    const backups = setup();
    await backups.archiveLocation.fetchPlace();
    const button = await screen.findByRole("button", { name: "Keep them in the instance's folder again" });
    ask.mockReset().mockResolvedValue(false);
    await fireEvent.click(button);
    expect(calls.some((c) => c.method === "DELETE")).toBe(false);
    expect(ask.mock.calls[0][0]).toContain("stay there");
    expect(ask.mock.calls[0][0]).toContain("not listed or pruned any more");

    place = folderPlace({ folderArchives: true });
    ask.mockResolvedValue(true);
    await fireEvent.click(button);
    await waitFor(() => expect(changed).toBe(1));
    expect(calls.at(-1).method).toBe("DELETE");
    expect(listReads).toBe(1);
    expect(await screen.findByText("In the instance's folder")).toBeInTheDocument();
    vi.unstubAllGlobals();
  });
});
