import "@testing-library/jest-dom";
import { render, fireEvent, waitFor, within } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import BackupsView from "../views/BackupsView.svelte";
import { createBackupsState } from "../state/backups.svelte.js";
import { backendOf, createPlaceController, keyFileHint, requestBody, schemeOf, variableFields, newPlaceState, clearSecrets } from "./backup-place.js";
import { selectedInstance } from "../state/app-state.js";
import { ask } from "../state/ask.svelte.js";

vi.mock("../state/ask.svelte.js", () => ({ ask: vi.fn(async () => true), askText: vi.fn(async () => "") }));


const BACKENDS = [
  {
    scheme: "s3",
    title: "S3 storage",
    example: "s3:https://s3.example.org/bucket/eln",
    variables: [
      { name: "AWS_ACCESS_KEY_ID", label: "Access Key ID", required: true, hint: "Found at AWS, MinIO, Backblaze B2 or Wasabi." },
      { name: "AWS_SECRET_ACCESS_KEY", label: "Secret Access Key", secret: true, required: true, hint: "Shown once at AWS, MinIO, Backblaze B2 or Wasabi." }
    ]
  },
  { scheme: "sftp", title: "SFTP server", example: "sftp://u@h//x", keyFile: "The private SSH key", keyFileRequired: true, variables: [] }
];
const folderPlace = (extra = {}) => ({ location: "", folder: "/work/inst/archive", set: [], hasKeyFile: false, backends: BACKENDS, folderArchives: false, ...extra });
const s3Place = (extra = {}) => folderPlace({ location: "s3:https://s3.example.org/bucket/eln", set: ["AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY"], ...extra });

describe("archive location helpers", () => {
  it("names the storage of a location", () => {
    expect(schemeOf("s3:https://h/b")).toBe("s3");
    expect(schemeOf("")).toBe("");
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
    const state = newPlaceState();
    state.location = " s3:https://h/b ";
    state.variables = { AWS_ACCESS_KEY_ID: " id ", AWS_SECRET_ACCESS_KEY: "" };
    state.password = "pw";
    expect(requestBody(state)).toEqual({ kind: "archive", location: "s3:https://h/b", variables: { AWS_ACCESS_KEY_ID: "id" }, keyFile: "", password: "pw" });
    expect(requestBody(state, true).takeOver).toBe(true);
    clearSecrets(state);
    expect(state.variables).toEqual({});
    expect(state.password).toBe("");
  });
});

// the place of the archives on the page
const section = () => within(document.getElementById("archive-location-section"));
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
      notify,
      getSelectedInstance: () => "inst",
      getCurrentPage: () => "backups",
      onArchivePlaceChanged: async () => {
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
      const m = /\/backups\/location(\/test)?(\?.*)?$/.exec(url);
      if (!m) {
        if (url.includes("/backups?type=archive")) listReads++;
        return reply([]);
      }
      calls.push({ method, suffix: m[1] || "", body, ...(m[2] ? { query: m[2] } : {}) });
      return respond(method, m[1] || "", body) || reply(place);
    });
  });
  afterEach(() => (globalThis.fetch = orig));

  async function open(backups) {
    await backups.archivePlace.fetchPlace();
    await fireEvent.click(await section().findByRole("button", { name: /^(Change|Set a remote place)$/ }));
  }

  it("shows Loading… while it runs, then the folder", async () => {
    let resolve;
    globalThis.fetch = vi.fn(() => new Promise((r) => (resolve = r)));
    const backups = setup();
    const p = backups.archivePlace.fetchPlace();
    expect(await section().findByText("Loading…")).toBeInTheDocument();
    resolve(new Response(JSON.stringify(folderPlace({ folderArchives: true })), { status: 200 }));
    await p;
    expect(await section().findByText("No remote place: the archives are kept on this computer only.")).toBeInTheDocument();
    expect(section().getByText(/Older archives are still in/)).toBeInTheDocument();
    expect(section().queryByRole("button", { name: /instance's folder again/ })).toBeNull();
  });

  it("offers to repair a stored place that can't be read", async () => {
    place = folderPlace({ problem: "the remote place of the archives can't be read: invalid JSON" });
    const backups = setup();
    await backups.archivePlace.fetchPlace();
    expect(await section().findByText("the remote place of the archives can't be read: invalid JSON")).toBeInTheDocument();
    expect(section().queryByText("No remote place: the archives are kept on this computer only.")).toBeNull();
    expect(section().getByRole("button", { name: "Change" })).toBeInTheDocument();
    expect(section().getByRole("button", { name: /instance's folder again/ })).toBeInTheDocument();
  });

  it("drops an answer that comes after another instance was chosen", async () => {
    let current = "a";
    let resolve;
    globalThis.fetch = vi.fn(() => new Promise((r) => (resolve = r)));
    const state = newPlaceState();
    state.place = folderPlace();
    const notify = { setError: vi.fn(), setSuccess: vi.fn() };
    const c = createPlaceController({ getInstance: () => current, notify, state });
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
    await backups.archivePlace.fetchPlace();
    expect(await section().findByText(/The place of the archives could not be loaded\. no luck/)).toBeInTheDocument();
    respond = () => undefined;
    await fireEvent.click(section().getByRole("button", { name: "Try again" }));
    expect(await section().findByText("No remote place: the archives are kept on this computer only.")).toBeInTheDocument();
  });

  it("builds the form from the storages: example, password fields, key file", async () => {
    const backups = setup();
    await open(backups);
    expect(section().getByLabelText("Location")).toHaveAttribute("placeholder", BACKENDS[0].example);
    expect(section().getByLabelText(/^Access Key ID/)).toHaveAttribute("type", "text");
    const secret = section().getByLabelText(/^Secret Access Key/);
    expect(secret).toHaveAttribute("type", "password");
    expect(secret).toHaveAttribute("autocomplete", "new-password");
    expect(section().getByLabelText("Password of the archives there")).toHaveAttribute("type", "password");
    expect(section().getByText("Only if the location already holds archives.")).toBeInTheDocument();
    expect(section().queryByLabelText("The private SSH key")).toBeNull();
    // each key's tip is the hint the API sends
    for (const [label, hint] of [["Access Key ID", "Found at AWS"], ["Secret Access Key", "Shown once at AWS"]]) {
      const tip = document.getElementById(section().getByRole("button", { name: `About ${label}` }).getAttribute("aria-describedby"));
      expect(tip.textContent).toContain(hint);
    }

    await fireEvent.change(section().getByLabelText("Storage"), { target: { value: "sftp" } });
    expect(section().getByLabelText("The private SSH key").tagName).toBe("TEXTAREA");
    expect(section().getByLabelText("Location")).toHaveAttribute("placeholder", BACKENDS[1].example);
    expect(section().queryByLabelText(/^Secret Access Key/)).toBeNull();
  });

  it("tests inside the form, and changes nothing", async () => {
    respond = (method, suffix) => (suffix === "/test" ? reply({ exists: false, archives: 0, others: [], message: "The location answers." }) : undefined);
    const backups = setup();
    await open(backups);
    await fireEvent.input(section().getByLabelText("Location"), { target: { value: "s3:https://h/b" } });
    await fireEvent.input(section().getByLabelText(/^Access Key ID/), { target: { value: "id" } });
    await fireEvent.click(section().getByRole("button", { name: "Test connection" }));
    expect(await section().findByText("The location answers.")).toBeInTheDocument();
    expect(calls.at(-1)).toEqual({ method: "POST", suffix: "/test", body: { kind: "archive", location: "s3:https://h/b", variables: { AWS_ACCESS_KEY_ID: "id" }, keyFile: "", password: "" } });
    expect(changed).toBe(0);

    respond = () => reply({ error: "s3:https://h/b can't be used: access denied" }, 400);
    await fireEvent.click(section().getByRole("button", { name: "Test connection" }));
    expect(await section().findByText(/access denied/)).toBeInTheDocument();
    expect(section().getByRole("alert")).toHaveTextContent("access denied");
  });

  it("asks for the password of archives that are there already", async () => {
    respond = (method, suffix) => (suffix === "/test" ? reply({ error: "there are archives there already", needsPassword: true }, 400) : undefined);
    const backups = setup();
    await open(backups);
    await fireEvent.input(section().getByLabelText("Location"), { target: { value: "s3:https://h/b" } });
    await fireEvent.click(section().getByRole("button", { name: "Test connection" }));
    expect(await section().findByText("There are archives there already. Give their password.")).toBeInTheDocument();
    expect(section().getByLabelText("Password of the archives there")).toBeInTheDocument();
    respond = (method, suffix) => (suffix === "/test" ? reply({ message: "The location answers." }) : undefined);
    await fireEvent.click(section().getByRole("button", { name: "Test connection" }));
    await section().findByText("The location answers.");
    expect(section().queryByText("There are archives there already. Give their password.")).toBeNull();
  });

  it("keeps a stored secret when the field is empty, and says so", async () => {
    place = s3Place();
    const backups = setup();
    await open(backups);
    expect(section().getByLabelText(/^Secret Access Key/)).toHaveAttribute("placeholder", "Stored; leave empty to keep it");
    expect(section().getByLabelText("Location")).toHaveValue(place.location);
    await fireEvent.change(section().getByLabelText("Storage"), { target: { value: "sftp" } });
    await fireEvent.change(section().getByLabelText("Storage"), { target: { value: "s3" } });
    expect(section().getByLabelText(/^Secret Access Key/)).toHaveAttribute("placeholder", "Stored; leave empty to keep it");
  });

  it("asks before it takes archives of another instance, then saves, reloads and clears the secrets", async () => {
    const saved = s3Place();
    respond = (method, suffix, body) => {
      if (method !== "POST" || suffix) return undefined;
      return body.takeOver
        ? reply({ place: saved, check: { exists: true, archives: 2, others: ["other"], keptKey: "inst-1.removed-1", message: "The logins stay under inst-1.removed-1." } })
        : reply({ error: "the location holds the archives of another instance", confirm: "takeOver", others: ["other"] }, 409);
    };
    const backups = setup();
    await open(backups);
    await fireEvent.input(section().getByLabelText("Location"), { target: { value: saved.location } });
    await fireEvent.input(section().getByLabelText(/^Secret Access Key/), { target: { value: "top-secret" } });
    await fireEvent.input(section().getByLabelText("Password of the archives there"), { target: { value: "archive-pw" } });
    await fireEvent.click(section().getByRole("button", { name: "Save" }));
    expect(await section().findByText(/belong to other/)).toBeInTheDocument();
    expect(backups.archivePlace.state.place.location).toBe("");
    expect(changed).toBe(0);

    await fireEvent.click(section().getByRole("button", { name: "Use them as this instance's" }));
    await waitFor(() => expect(changed).toBe(1));
    expect(calls.at(-1).body).toMatchObject({ takeOver: true, password: "archive-pw", variables: { AWS_SECRET_ACCESS_KEY: "top-secret" } });
    expect(notify.setSuccess.mock.calls.at(-1)[0]).toContain("The logins stay under inst-1.removed-1.");
    // the list of archives was read again, the form is closed, nothing typed is left
    expect(listReads).toBe(1);
    expect(section().queryByLabelText("Location")).toBeNull();
    const state = backups.archivePlace.state;
    expect(state.open).toBe(false);
    expect([state.password, state.keyFile, JSON.stringify(state.variables)]).toEqual(["", "", "{}"]);
    expect(await section().findByText(saved.location)).toBeInTheDocument();
  });

  it("clears what was typed when the form is closed", async () => {
    const backups = setup();
    await open(backups);
    await fireEvent.input(section().getByLabelText("Password of the archives there"), { target: { value: "archive-pw" } });
    await fireEvent.click(section().getByRole("button", { name: "Close" }));
    expect(backups.archivePlace.state.password).toBe("");
    await fireEvent.click(section().getByRole("button", { name: "Set a remote place" }));
    expect(section().getByLabelText("Password of the archives there")).toHaveValue("");
  });

  it("goes back to the folder only after the confirmation", async () => {
    place = s3Place({ local: true });
    const backups = setup();
    await backups.archivePlace.fetchPlace();
    const button = await section().findByRole("button", { name: "Keep them in the instance's folder again" });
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
    expect(await section().findByText("No remote place: the archives are kept on this computer only.")).toBeInTheDocument();
    vi.unstubAllGlobals();
  });

  it("asks with the server's words before leaving the only copies at the place", async () => {
    place = s3Place({ local: false });
    const backups = setup();
    await backups.archivePlace.fetchPlace();
    const button = await section().findByRole("button", { name: "Keep them in the instance's folder again" });
    const warning = "The archives of inst are kept only at s3:https://s3.example.org/bucket/eln: those are the only copies. Going back to this computer, chemOrc no longer lists or prunes them; the logins that reach them stay in chem_orc.credentials under a kept key, which `chemOrc system maintain credentials forget` drops once they are no longer needed.";
    respond = (method, suffix, body) => {
      const last = calls.at(-1);
      if (method !== "DELETE") return undefined;
      if (!(last.query || "").includes("leaveOnlyCopies=true")) return reply({ error: warning, confirm: "leaveOnlyCopies" }, 409);
      return reply({ ...folderPlace(), keptKey: "inst-1.removed-20261222-100000", message: "The logins of s3:https://s3.example.org/bucket/eln stay under the key inst-1.removed-20261222-100000." });
    };
    ask.mockReset().mockResolvedValue(false);
    await fireEvent.click(button);
    await waitFor(() => expect(ask).toHaveBeenCalledTimes(1));
    expect(ask.mock.calls[0][0]).toContain(warning);
    expect(calls.filter((c) => c.method === "DELETE").length).toBe(1);
    expect(changed).toBe(0);

    ask.mockReset().mockResolvedValue(true);
    await fireEvent.click(button);
    await waitFor(() => expect(changed).toBe(1));
    const deletes = calls.filter((c) => c.method === "DELETE");
    expect(deletes.at(-1).query || "").toContain("leaveOnlyCopies=true");
    expect(ask).toHaveBeenCalledTimes(1);
    expect(notify.setSuccess.mock.calls.at(-1)[0]).toContain("inst-1.removed-20261222-100000");
  });
});

describe("a request still under way when another instance is chosen", () => {
  const orig = globalThis.fetch;
  afterEach(() => (globalThis.fetch = orig));

  it("neither ends nor marks the one of that instance", async () => {
    let name = "one";
    const ends = {};
    globalThis.fetch = vi.fn((url) => new Promise((done, fail) => (ends[url.includes("/one/") ? "one" : "two"] = { done: () => done(new Response("{}")), fail })));
    const state = newPlaceState();
    const place = createPlaceController({ notify: { setError() {}, setSuccess() {}, setLoading() {} }, getInstance: () => name, state });
    const first = place.test();
    name = "two";
    place.reset();
    const second = place.test();
    ends.one.fail(new Error("connection lost"));
    await first;
    expect([state.working, state.result]).toEqual([true, null]);
    ends.two.done();
    await second;
    expect(state.working).toBe(false);
  });
});
