import "@testing-library/jest-dom";
import { render, screen, fireEvent, waitFor, within } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, vi } from "vitest";
import AskDialog from "../components/AskDialog.svelte";
import PluginsView from "../views/PluginsView.svelte";
import { createSettingsState } from "./system-settings.svelte.js";
import { describeChange } from "./shibboleth-guide.svelte.js";
import { firstUnfinished, mailtoLink } from "./sign-in-guide.svelte.js";

const reply = (data, ok = true, status = 200) => Promise.resolve({ ok, status, json: () => Promise.resolve(data), text: () => Promise.resolve(JSON.stringify(data)) });

const signIn = { enable: false, label: "Shibboleth", uid: "eppn", email: "mail", first_name: "givenName", last_name: "sn" };

function instance(over = {}) {
  return {
    name: "alpha",
    address: "https://eln.example.org",
    entityId: "https://eln.example.org/shibboleth",
    answersTo: "https://eln.example.org/Shibboleth.sso/SAML2/POST",
    metadataUrl: "https://eln.example.org/Shibboleth.sso/Metadata",
    appId: "alpha",
    mailSubject: "Registration of a SAML 2 service provider: eln.example.org",
    mailBody: "Hello,\n\nplease register us & ours.",
    registration: null,
    signIn,
    signInRead: true,
    otherSignIns: ["openid_connect"],
    accounts: 0,
    steps: [
      { key: "register", title: "Register the instance with the IdP", state: "todo", text: "Send the people who run the IdP the metadata file." },
      { key: "sign-in", title: "Switch the sign-in on in the ELN", state: "todo", text: "The ELN shows no Shibboleth button yet." },
      { key: "test", title: "Try it", state: "todo", text: "This comes after the ELN shows its button." }
    ],
    ...over
  };
}

function checklist(over = {}) {
  return {
    apache: "chemorc",
    elsewhere: false,
    own: { folder: "", files: [], hosts: [], commands: [] },
    steps: [
      { key: "apache", title: "Choose the Apache the browsers reach", state: "done", text: "It is chemOrc's own one." },
      { key: "proxy", title: "Prepare the reverse proxy", state: "done", text: "Apache is running with HTTPS." },
      { key: "idp", title: "Tell the proxy about your IdP", state: "todo", text: "The people who run your IdP have its metadata." }
    ],
    instances: [instance()],
    configured: true,
    contactHelp: "The error page names this address.",
    keyBitsDefault: 3072,
    keyBitsAllowed: [3072, 4096],
    idpMetadata: "",
    idpEntityId: "",
    contact: "",
    attributes: ["eppn", "mail", "givenName", "sn", "pairwise-id"],
    ...over
  };
}

const report = {
  entityId: "https://idp.example.org/idp",
  name: "Example University",
  signInAddresses: ["https://idp.example.org/sso"],
  scopes: ["example.org"],
  certificates: [{ name: "idp.example.org", until: "2031-05-01T00:00:00Z", daysLeft: 1600 }],
  warnings: ["It is valid until 2027-01-01 only."]
};

describe("helpers", () => {
  it("finds the first step that is not done", () => {
    expect(firstUnfinished([{ key: "a", state: "done" }, { key: "b", state: "waiting" }, { key: "c", state: "todo" }])).toBe("b");
    expect(firstUnfinished([{ key: "a", state: "done" }])).toBe("");
  });

  it("encodes the e-mail for the mail program", () => {
    expect(mailtoLink("A & B", "x\ny")).toBe("mailto:?subject=A%20%26%20B&body=x%0Ay");
  });

  it("says in words what saving changes", () => {
    expect(describeChange(signIn, signIn)).toEqual([]);
    expect(describeChange(signIn, { ...signIn, enable: true })).toEqual(['Show the button "Login with Shibboleth" on the start page.']);
    expect(describeChange({ ...signIn, enable: true }, { ...signIn, enable: true, label: "Uni" })).toEqual(['Change the button from "Login with Shibboleth" to "Login with Uni".']);
    expect(describeChange({ ...signIn, enable: true }, { ...signIn, enable: false })).toEqual(['Take the button "Login with Shibboleth" off the start page.']);
    expect(describeChange(signIn, { ...signIn, uid: "pairwise-id" })).toEqual(['Take the ID of the user from "pairwise-id" instead of "eppn".']);
  });
});

describe("the guide", () => {
  let state;
  let posts;
  let answers;
  let proxyStatus;

  beforeEach(() => {
    posts = [];
    answers = { checklist: checklist() };
    proxyStatus = { status: "Running", type: "apache", airgapped: false };
    globalThis.fetch = vi.fn((url, options = {}) => {
      if (options.method === "POST") {
        posts.push({ url, body: options.body ? JSON.parse(options.body) : null });
        const hit = Object.entries(answers.post || {}).find(([suffix]) => url.endsWith(suffix));
        return hit ? hit[1]() : reply({ status: "success" });
      }
      if (url.endsWith("/api/system/sign-in/shibboleth")) return reply(answers.checklist);
      if (url.endsWith("/api/system/proxy/status")) return reply(proxyStatus);
      return reply({});
    });
    state = createSettingsState({ notify: { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() } });
  });

  async function open() {
    render(AskDialog);
    render(PluginsView, { settings: state });
    await fireEvent.click(screen.getByRole("button", { name: "Set up Shibboleth sign-in" }));
    await screen.findByRole("heading", { name: "Set up Shibboleth sign-in" });
  }

  it("with nothing set up shows each step with its state in words and opens the first unfinished", async () => {
    await open();
    const idp = (await screen.findByText("Tell the proxy about your IdP")).closest("details");
    const proxy = screen.getByText("Prepare the reverse proxy").closest("details");
    expect(within(proxy).getByText(/Done/)).toBeInTheDocument();
    expect(within(idp).getByText(/To do/)).toBeInTheDocument();
    expect(idp.open).toBe(true);
    expect(proxy.open).toBe(false);
    expect(screen.getByText("Register the instance with the IdP").closest("details").open).toBe(false);
    const info = screen.getByRole("button", { name: "About Shibboleth sign-in" });
    expect(document.getElementById(info.getAttribute("aria-describedby")).textContent).toMatch(/take days/);
  });

  it("checks the IdP first, shows its report, and only then offers to use it", async () => {
    answers.post = { "/shibboleth/idp/check": () => reply(report), "/shibboleth/idp": () => reply({ idp: report, restartInstances: ["alpha"] }) };
    await open();
    await fireEvent.input(await screen.findByLabelText("Address of the metadata"), { target: { value: "https://idp.example.org/md" } });
    expect(screen.queryByRole("button", { name: "Use this IdP" })).not.toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: "Check" }));
    expect(await screen.findByText("Example University")).toBeInTheDocument();
    expect(screen.getByText("https://idp.example.org/sso")).toBeInTheDocument();
    expect(screen.getByText(/valid until 2031-05-01 \(1600 days\)/)).toBeInTheDocument();
    expect(screen.getByText("It is valid until 2027-01-01 only.")).toBeInTheDocument();
    expect(screen.getByText(/builds a new image of the proxy. This takes some minutes, and the proxy restarts/)).toBeInTheDocument();
    expect(screen.getByText("The error page names this address.")).toBeInTheDocument();

    await fireEvent.input(screen.getByLabelText("Contact address on the error pages"), { target: { value: "help@example.org" } });
    await fireEvent.click(screen.getByRole("button", { name: "Use this IdP" }));
    await waitFor(() => expect(posts.map((p) => p.url.replace(/^.*sign-in\//, ""))).toEqual(["shibboleth/idp/check", "shibboleth/idp"]));
    expect(posts[1].body).toEqual({ source: "https://idp.example.org/md", contact: "help@example.org", keyBits: 3072 });
    // the proxy's type did not change: the instances to restart are the proxy form's
    await waitFor(() => expect(state.restartInstances).toEqual(["alpha"]));
  });

  it("asks before it changes another proxy to Apache", async () => {
    proxyStatus = { ...proxyStatus, type: "nginx" };
    answers.post = { "/shibboleth/idp/check": () => reply(report), "/shibboleth/idp": () => reply({ idp: report, restartInstances: [] }) };
    await open();
    await fireEvent.input(await screen.findByLabelText("Address of the metadata"), { target: { value: "https://idp.example.org/md" } });
    await fireEvent.click(screen.getByRole("button", { name: "Check" }));
    await screen.findByText("Example University");
    expect(screen.getByText(/The proxy is nginx now: it becomes an Apache/)).toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: "Use this IdP" }));
    const card = await screen.findByRole("dialog", { name: "Change the Proxy to Apache" });
    await fireEvent.click(within(card).getByRole("button", { name: "Cancel" }));
    expect(posts.some((p) => p.url.endsWith("/shibboleth/idp"))).toBe(false);
  });

  it("does not turn a Traefik proxy into Apache, and shows the server's reason", async () => {
    proxyStatus = { ...proxyStatus, type: "traefik" };
    const reason = "chemOrc changes the reverse proxy from nginx to Traefik or Apache only, not from traefik to apache.";
    answers.post = { "/shibboleth/idp/check": () => reply(report), "/shibboleth/idp": () => reply({ error: reason }, false, 400) };
    await open();
    await fireEvent.input(await screen.findByLabelText("Address of the metadata"), { target: { value: "https://idp.example.org/md" } });
    await fireEvent.click(screen.getByRole("button", { name: "Check" }));
    await screen.findByText("Example University");
    expect(screen.queryByText(/it becomes an Apache/)).not.toBeInTheDocument();
    expect(screen.getByText(/does not become an Apache: remove the proxy first/)).toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: "Use this IdP" }));
    expect(await screen.findByText(reason)).toBeInTheDocument();
    expect(screen.queryByRole("dialog", { name: "Change the Proxy to Apache" })).not.toBeInTheDocument();
  });

  it("says why a federation's file is refused and offers nothing to use", async () => {
    answers.post = { "/shibboleth/idp/check": () => reply({ error: "it describes 2000 identity providers, as a federation's file does." }, false, 400) };
    await open();
    await fireEvent.click(await screen.findByLabelText("A file"));
    const file = new File(["<x/>"], "federation.xml");
    file.text = () => Promise.resolve("<x/>");
    await fireEvent.change(screen.getByLabelText("File with the metadata"), { target: { files: [file] } });
    await fireEvent.click(await screen.findByRole("button", { name: "Check" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("a federation's file");
    expect(posts[0].body).toEqual({ content: "<x/>" });
    expect(screen.queryByRole("button", { name: "Use this IdP" })).not.toBeInTheDocument();
  });

  it("when waiting for the IdP shows the values, the e-mail, and the buttons that note the answer", async () => {
    answers.checklist = checklist({
      idpEntityId: "https://idp.example.org/idp",
      idpMetadata: "https://idp.example.org/md",
      steps: [
        { key: "apache", title: "Choose the Apache the browsers reach", state: "done", text: "It is chemOrc's own one." },
        { key: "proxy", title: "Prepare the reverse proxy", state: "done", text: "Apache is running with HTTPS." },
        { key: "idp", title: "Tell the proxy about your IdP", state: "done", text: "The proxy sends sign-ins to https://idp.example.org/idp." }
      ],
      instances: [
        instance({
          registration: { state: "sent", since: "2026-12-01", as: "x" },
          steps: [
            { key: "register", title: "Register the instance with the IdP", state: "waiting", text: "Sent on 2026-12-01." },
            { key: "sign-in", title: "Switch the sign-in on in the ELN", state: "todo", text: "…" },
            { key: "test", title: "Try it", state: "todo", text: "…" }
          ]
        })
      ]
    });
    await open();
    const register = (await screen.findByText("Register the instance with the IdP")).closest("details");
    expect(register.open).toBe(true);
    expect(within(register).getByText(/Waiting/)).toBeInTheDocument();
    expect(within(register).getByText("https://eln.example.org/shibboleth")).toBeInTheDocument();
    expect(within(register).getByRole("link", { name: "Download the metadata file" })).toHaveAttribute("href", "/api/instances/alpha/sign-in/shibboleth/metadata");
    expect(within(register).getByRole("link", { name: "Open in e-mail program" }).getAttribute("href")).toContain("body=Hello%2C%0A%0Aplease%20register%20us%20%26%20ours.");
    expect(within(register).queryByRole("button", { name: "I have sent it" })).not.toBeInTheDocument();
    await fireEvent.click(within(register).getByRole("button", { name: "They confirmed it" }));
    await waitFor(() => expect(posts.at(-1)).toEqual({ url: "/api/instances/alpha/sign-in/shibboleth/registration", body: { state: "confirmed" } }));
  });

  it("copies a value and says so in the live region", async () => {
    globalThis.navigator.clipboard = { writeText: vi.fn(() => Promise.resolve()) };
    answers.checklist = checklist({ idpEntityId: "https://idp.example.org/idp" });
    await open();
    await fireEvent.click(await screen.findByRole("button", { name: "Copy the entity ID" }));
    expect(navigator.clipboard.writeText).toHaveBeenCalledWith("https://eln.example.org/shibboleth");
    await waitFor(() => expect(screen.getByText("Copied the entity ID.")).toBeInTheDocument());
  });

  it("says before saving what changes, and leaves other sign-ins alone", async () => {
    answers.checklist = checklist({ idpEntityId: "https://idp.example.org/idp" });
    answers.post = { "/sign-in/shibboleth": () => reply({ changed: true }) };
    await open();
    const step = (await screen.findByText("Switch the sign-in on in the ELN")).closest("details");
    expect(within(step).getByRole("button", { name: "Save" })).toBeDisabled();
    expect(within(step).getByText("Nothing to change.")).toBeInTheDocument();
    expect(within(step).getByText(/openid_connect, stay as they are/)).toBeInTheDocument();
    await fireEvent.click(within(step).getByLabelText("Show a Shibboleth button on the start page"));
    await fireEvent.input(within(step).getByLabelText("Name on the button"), { target: { value: "Example University" } });
    expect(within(step).getByText("Login with Example University")).toBeInTheDocument();
    expect(within(step).getByText(/Show the button "Login with Example University" on the start page/)).toBeInTheDocument();
    await fireEvent.click(within(step).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(posts.at(-1)).toEqual({ url: "/api/instances/alpha/sign-in/shibboleth", body: { ...signIn, enable: true, label: "Example University" } }));
    // the restart is asked for, not done
    const card = await screen.findByRole("dialog", { name: "Restart the Instance" });
    await fireEvent.click(within(card).getByRole("button", { name: "Cancel" }));
    expect(posts.some((p) => p.url.endsWith("/restart"))).toBe(false);
  });

  it("does not save over a sign-in that could not be read", async () => {
    answers.checklist = checklist({ idpEntityId: "https://idp.example.org/idp", instances: [instance({ signInRead: false })] });
    await open();
    const step = (await screen.findByText("Switch the sign-in on in the ELN")).closest("details");
    await fireEvent.input(within(step).getByLabelText("Name on the button"), { target: { value: "Example University" } });
    expect(within(step).getByRole("button", { name: "Save" })).toBeDisabled();
    expect(within(step).getByText(/these are only the defaults/)).toBeInTheDocument();
  });

  it("lists two certificates that read the same", async () => {
    answers.post = { "/shibboleth/idp/check": () => reply({ ...report, certificates: [report.certificates[0], report.certificates[0]] }) };
    await open();
    await fireEvent.input(await screen.findByLabelText("Address of the metadata"), { target: { value: "https://idp.example.org/md" } });
    await fireEvent.click(screen.getByRole("button", { name: "Check" }));
    expect(await screen.findAllByText(/valid until 2031-05-01/)).toHaveLength(2);
  });

  it("keeps the instances to restart when the next step finds none", async () => {
    answers.post = { "/shibboleth/idp/check": () => reply(report), "/shibboleth/idp": () => reply({ idp: report, restartInstances: [] }) };
    state.noteRestartInstances(["beta"]);
    await open();
    await fireEvent.input(await screen.findByLabelText("Address of the metadata"), { target: { value: "https://idp.example.org/md" } });
    await fireEvent.click(screen.getByRole("button", { name: "Check" }));
    await fireEvent.click(await screen.findByRole("button", { name: "Use this IdP" }));
    await waitFor(() => expect(posts).toHaveLength(2));
    expect(state.restartInstances).toEqual(["beta"]);
  });

  it("lists the results of the checks and the accounts that signed in", async () => {
    answers.checklist = checklist({ idpEntityId: "https://idp.example.org/idp", instances: [instance({ accounts: 3 })] });
    answers.post = { "/shibboleth/check": () => reply({ checks: [{ title: "The IdP's metadata", ok: true, text: "It describes Example University." }, { title: "The button in the ELN", ok: false, text: "the ELN shows none." }] }) };
    await open();
    await fireEvent.click(await screen.findByRole("button", { name: "Run the checks" }));
    const list = await screen.findByRole("list", { name: "Results of the checks" });
    expect(within(list).getByText("OK")).toBeInTheDocument();
    expect(within(list).getByText("Failed")).toBeInTheDocument();
    expect(within(list).getByText("the ELN shows none.")).toBeInTheDocument();
    expect(screen.getByText("1 of 2 checks failed.")).toBeInTheDocument();
    expect(screen.getByText(/private \(incognito\) window/)).toBeInTheDocument();
    expect(screen.getByText(/accounts have\s+signed in with Shibboleth so far/)).toBeInTheDocument();
  });

  it("comes back with the state the server has", async () => {
    await open();
    await screen.findByText("Tell the proxy about your IdP");
    await fireEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(screen.queryByRole("heading", { name: "Set up Shibboleth sign-in" })).not.toBeInTheDocument();
    answers.checklist = checklist({ idpEntityId: "https://idp.example.org/idp", steps: [{ key: "apache", title: "Choose", state: "done", text: "." }, { key: "proxy", title: "Prepare the reverse proxy", state: "done", text: "." }, { key: "idp", title: "Tell the proxy about your IdP", state: "done", text: "The proxy sends sign-ins to https://idp.example.org/idp." }] });
    await fireEvent.click(screen.getByRole("button", { name: "Set up Shibboleth sign-in" }));
    expect(await screen.findByText("The proxy sends sign-ins to https://idp.example.org/idp.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Change the IdP" })).toBeInTheDocument();
  });
});

const own = {
  folder: "/work/shibboleth",
  files: [
    { name: "shibboleth2.xml", text: "<SPConfig/>" },
    { name: "chemorc-alpha.conf", text: "ProxyPass / http://127.0.0.1:4000/" }
  ],
  hosts: [{ host: "eln.example.org", include: "Include /etc/apache2/chemorc/alpha.conf", example: "<VirtualHost *:443>\n</VirtualHost>" }],
  commands: [
    { for: "Debian, Ubuntu", lines: "sudo apt install apache2 libapache2-mod-shib" },
    { for: "Red Hat, Rocky, Alma, Fedora", lines: "sudo dnf install httpd mod_ssl shibboleth" }
  ]
};

const stepOf = (key, state = "todo", text = ".") => ({ key, title: `Title of ${key}`, state, text });

describe("the three Apaches", () => {
  let state;
  let posts;
  let answers;

  beforeEach(() => {
    posts = [];
    answers = { checklist: checklist(), post: {} };
    globalThis.fetch = vi.fn((url, options = {}) => {
      if (options.method === "POST") {
        posts.push({ url, body: options.body ? JSON.parse(options.body) : null });
        const hit = Object.entries(answers.post).find(([suffix]) => url.endsWith(suffix));
        return hit ? hit[1]() : reply({ status: "success" });
      }
      if (url.endsWith("/api/system/sign-in/shibboleth")) return reply(answers.checklist);
      if (url.endsWith("/api/system/proxy/status")) return reply({ status: "Running", type: "apache", airgapped: false });
      return reply({});
    });
    globalThis.navigator.clipboard = { writeText: vi.fn(() => Promise.resolve()) };
    state = createSettingsState({ notify: { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() } });
  });

  async function open() {
    render(AskDialog);
    render(PluginsView, { settings: state });
    await fireEvent.click(screen.getByRole("button", { name: "Set up Shibboleth sign-in" }));
    await screen.findByRole("heading", { name: "Set up Shibboleth sign-in" });
  }

  const titles = () => [...document.querySelectorAll(".step-title")].map((e) => e.textContent.replace(/\s+/g, " ").trim());
  const numbers = () => [...document.querySelectorAll(".step .number")].map((e) => e.textContent);

  it("numbers the steps of chemOrc's own Apache from the list", async () => {
    await open();
    await screen.findByText("Tell the proxy about your IdP");
    expect(numbers()).toEqual(["1", "2", "3", "4", "5", "6"]);
    expect(titles()[0]).toContain("Choose the Apache the browsers reach");
  });

  it("numbers the steps of an Apache with files for it, and the instance steps go on", async () => {
    answers.checklist = checklist({
      apache: "own",
      own,
      steps: [stepOf("apache", "done"), stepOf("idp", "done"), stepOf("install")]
    });
    await open();
    await screen.findByText("Title of install");
    expect(titles().slice(0, 3).map((t) => t.replace(/Step \d: /, ""))).toEqual(expect.arrayContaining([expect.stringContaining("Title of apache")]));
    expect(numbers()).toEqual(["1", "2", "3", "4", "5", "6"]);
    expect(screen.queryByRole("combobox", { name: /Size of the key/ })).not.toBeInTheDocument();
  });

  it("numbers the two steps of an Apache with Shibboleth already", async () => {
    answers.checklist = checklist({ apache: "own-shibboleth", own, steps: [stepOf("apache", "done"), stepOf("install")] });
    await open();
    await screen.findByText("Title of install");
    expect(numbers()).toEqual(["1", "2", "3", "4", "5"]);
  });

  it("sends the choice of the Apache and offers the restart for the reason of the port", async () => {
    answers.checklist = checklist({ apache: "", steps: [stepOf("apache", "todo"), stepOf("proxy", "todo"), stepOf("idp")] });
    answers.post = { "/shibboleth/apache": () => reply({ restartInstances: ["alpha"] }) };
    await open();
    const step = (await screen.findByText("Title of apache")).closest("details");
    expect(within(step).getByLabelText(/chemOrc's own Apache/)).toBeChecked();
    expect(within(step).queryByLabelText("It runs on another machine, or in a container")).not.toBeInTheDocument();
    await fireEvent.click(within(step).getByLabelText(/Your institution's Apache, without Shibboleth/));
    await fireEvent.click(within(step).getByLabelText("It runs on another machine, or in a container"));
    expect(within(step).getByText("Only that Apache may reach the port of the ELN. Limit it in your firewall: whoever else reaches the port can sign in as any user.")).toBeInTheDocument();
    await fireEvent.click(within(step).getByRole("button", { name: "Use this Apache" }));
    await waitFor(() => expect(posts.at(-1)).toEqual({ url: "/api/system/sign-in/shibboleth/apache", body: { apache: "own", elsewhere: true } }));
    expect(await within(step).findByText("The port of alpha opens differently after a restart.")).toBeInTheDocument();
    await waitFor(() => expect(state.restartInstances).toEqual(["alpha"]));
    expect(within(step).getByRole("button", { name: "Restart alpha" })).toBeInTheDocument();
    expect(screen.queryByText(/The proxy can't reach/)).not.toBeInTheDocument();
    answers.post = { "/api/system/proxy/configure": () => reply({ status: "success", restartInstances: ["alpha"] }) };
    await state.saveProxyConfig();
    expect(await screen.findByText(/The proxy can't reach alpha/)).toBeInTheDocument();
  });

  it("shows no warning while it runs on this machine, and forgets the box for chemOrc's own", async () => {
    answers.checklist = checklist({ apache: "own", own, steps: [stepOf("apache", "done"), stepOf("idp"), stepOf("install")] });
    await open();
    const step = (await screen.findByText("Title of apache")).closest("details");
    await fireEvent.click(within(step).getByText("Title of apache"));
    expect(within(step).queryByText(/Only that Apache may reach the port/)).not.toBeInTheDocument();
    await fireEvent.click(within(step).getByLabelText("It runs on another machine, or in a container"));
    await fireEvent.click(within(step).getByLabelText(/chemOrc's own Apache/));
    expect(within(step).queryByLabelText("It runs on another machine, or in a container")).not.toBeInTheDocument();
    await fireEvent.click(within(step).getByRole("button", { name: "Use this Apache" }));
    await waitFor(() => expect(posts.at(-1).body).toEqual({ apache: "chemorc", elsewhere: false }));
  });

  it("shows the reason in words when the Apache can't be chosen", async () => {
    answers.checklist = checklist({ apache: "", steps: [stepOf("apache", "todo"), stepOf("proxy"), stepOf("idp")] });
    answers.post = { "/shibboleth/apache": () => reply({ error: "chemOrc's proxy is set up." }, false, 400) };
    await open();
    const step = (await screen.findByText("Title of apache")).closest("details");
    await fireEvent.click(within(step).getByLabelText(/Your institution's Apache, without Shibboleth/));
    await fireEvent.click(within(step).getByRole("button", { name: "Use this Apache" }));
    expect(await within(step).findByText("chemOrc's proxy is set up.")).toBeInTheDocument();
  });

  it("opens the proxy form with Apache chosen", async () => {
    answers.checklist = checklist({ steps: [stepOf("apache", "done"), stepOf("proxy", "todo"), stepOf("idp")] });
    state.proxyType = "nginx";
    await open();
    const step = (await screen.findByText("Title of proxy")).closest("details");
    await fireEvent.click(within(step).getByRole("button", { name: "Open the proxy form" }));
    expect(state.proxyType).toBe("apache");
  });

  describe("the install step", () => {
    beforeEach(() => {
      answers.checklist = checklist({ apache: "own", own, steps: [stepOf("apache", "done"), stepOf("idp", "done"), stepOf("install", "todo", "Your Apache doesn't answer yet.")] });
    });

    it("shows the commands of a family with a Copy button, and its include line", async () => {
      await open();
      const step = (await screen.findByText("Title of install")).closest("details");
      expect(within(step).getByText("chemOrc changes nothing in your Apache. Put the files in place with these commands.")).toBeInTheDocument();
      expect(within(step).getByLabelText("Debian, Ubuntu")).toBeChecked();
      expect(within(step).getByText("sudo apt install apache2 libapache2-mod-shib")).toBeInTheDocument();
      await fireEvent.click(within(step).getByRole("button", { name: "Copy the commands" }));
      expect(navigator.clipboard.writeText).toHaveBeenCalledWith("sudo apt install apache2 libapache2-mod-shib");
      await fireEvent.click(within(step).getByRole("button", { name: "Copy the include line of eln.example.org" }));
      expect(navigator.clipboard.writeText).toHaveBeenLastCalledWith("Include /etc/apache2/chemorc/alpha.conf");
      expect(within(step).queryByText(/\/etc\/httpd\/chemorc/)).not.toBeInTheDocument();
    });

    it("names the include folder of Red Hat in one line", async () => {
      await open();
      const step = (await screen.findByText("Title of install")).closest("details");
      await fireEvent.click(within(step).getByLabelText("Red Hat, Rocky, Alma, Fedora"));
      expect(within(step).getByText("sudo dnf install httpd mod_ssl shibboleth")).toBeInTheDocument();
      expect(within(step).getByText("Include /etc/httpd/chemorc/alpha.conf")).toBeInTheDocument();
      expect(within(step).getByText("For Red Hat the include folder is /etc/httpd/chemorc, not /etc/apache2/chemorc.")).toBeInTheDocument();
    });

    it("has the whole virtual host and each file under a details, and the folder", async () => {
      await open();
      const step = (await screen.findByText("Title of install")).closest("details");
      const example = within(step).getByText("A whole virtual host, for an Apache without one").closest("details");
      expect(example.textContent).toContain("<VirtualHost *:443>");
      const file = within(step).getByText("shibboleth2.xml").closest("details");
      expect(file.textContent).toContain("<SPConfig/>");
      expect(within(step).getByText("/work/shibboleth")).toBeInTheDocument();
      await fireEvent.click(within(file).getByRole("button", { name: "Copy shibboleth2.xml" }));
      expect(navigator.clipboard.writeText).toHaveBeenLastCalledWith("<SPConfig/>");
    });

    it("downloads a file from its text without a request", async () => {
      URL.createObjectURL = vi.fn(() => "blob:x");
      URL.revokeObjectURL = vi.fn();
      const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function () {
        click.seen = { name: this.download, href: this.href };
      });
      await open();
      const step = (await screen.findByText("Title of install")).closest("details");
      const before = fetch.mock.calls.length;
      await fireEvent.click(within(step).getByRole("button", { name: "Download chemorc-alpha.conf" }));
      expect(click.seen).toEqual({ name: "chemorc-alpha.conf", href: "blob:x" });
      const blob = URL.createObjectURL.mock.calls[0][0];
      expect(await blob.text()).toBe("ProxyPass / http://127.0.0.1:4000/");
      expect(fetch.mock.calls.length).toBe(before);
      click.mockRestore();
    });

    it("reads the guide again on Check again", async () => {
      await open();
      const step = (await screen.findByText("Title of install")).closest("details");
      const before = fetch.mock.calls.filter(([u]) => u.endsWith("/api/system/sign-in/shibboleth")).length;
      await fireEvent.click(within(step).getByRole("button", { name: "Check again" }));
      await waitFor(() => expect(fetch.mock.calls.filter(([u]) => u.endsWith("/api/system/sign-in/shibboleth")).length).toBe(before + 1));
    });
  });

  describe("the IdP step", () => {
    async function check() {
      answers.post = { "/idp/check": () => reply(report), "/idp": () => reply({ idp: report, restartInstances: [] }) };
      await open();
      await fireEvent.input(await screen.findByLabelText("Address of the metadata"), { target: { value: "https://idp.example.org/md" } });
      await fireEvent.click(screen.getByRole("button", { name: "Check" }));
      await screen.findByText("Example University");
    }

    it("offers the key size of chemOrc's own Apache and sends it", async () => {
      await open();
      await fireEvent.input(await screen.findByLabelText("Address of the metadata"), { target: { value: "https://idp.example.org/md" } });
      answers.post = { "/idp/check": () => reply(report), "/idp": () => reply({ idp: report, restartInstances: [] }) };
      await fireEvent.click(screen.getByRole("button", { name: "Check" }));
      await screen.findByText("Example University");
      const select = screen.getByLabelText(/Size of the key/);
      expect([...select.options].map((o) => o.textContent)).toEqual(["3072", "4096"]);
      await fireEvent.change(select, { target: { value: "4096" } });
      await fireEvent.click(screen.getByRole("button", { name: "Use this IdP" }));
      await waitFor(() => expect(posts.at(-1).body).toMatchObject({ keyBits: 4096 }));
    });

    it("for an Apache of the institution has no key size, and says the files are made for it", async () => {
      answers.checklist = checklist({ apache: "own", own, steps: [stepOf("apache", "done"), stepOf("idp"), stepOf("install")] });
      await check();
      expect(screen.queryByLabelText(/Size of the key/)).not.toBeInTheDocument();
      expect(screen.queryByText(/builds a new image of the proxy/)).not.toBeInTheDocument();
      expect(screen.getByText("This makes the files for your Apache. You put them in place in the next step.")).toBeInTheDocument();
      await fireEvent.click(screen.getByRole("button", { name: "Use this IdP" }));
      await waitFor(() => expect(posts.at(-1)).toEqual({ url: "/api/system/sign-in/shibboleth/idp", body: { source: "https://idp.example.org/md", contact: "" } }));
    });

    it("takes Shibboleth off behind a question, and names the ELNs that still show the button", async () => {
      answers.checklist = checklist({
        idpEntityId: "https://idp.example.org/idp",
        steps: [stepOf("apache", "done"), stepOf("proxy", "done"), { ...stepOf("idp", "done"), text: "The proxy sends sign-ins to https://idp.example.org/idp." }]
      });
      answers.post = { "/shibboleth/off": () => reply({ stillOn: ["alpha"] }) };
      await open();
      await fireEvent.click(await screen.findByRole("button", { name: "Take Shibboleth off" }));
      const card = await screen.findByRole("dialog", { name: "Take Shibboleth Off" });
      await fireEvent.click(within(card).getByRole("button", { name: "Cancel" }));
      expect(posts).toEqual([]);
      await fireEvent.click(screen.getByRole("button", { name: "Take Shibboleth off" }));
      await fireEvent.click(within(await screen.findByRole("dialog", { name: "Take Shibboleth Off" })).getByRole("button", { name: "Take Shibboleth Off" }));
      await waitFor(() => expect(posts).toEqual([{ url: "/api/system/sign-in/shibboleth/off", body: null }]));
      expect(await screen.findByText("The ELN of alpha still shows the button, which leads nowhere now. Switch it off in its step.")).toBeInTheDocument();
    });
  });

  describe("an Apache with Shibboleth already", () => {
    it("takes any name for the attributes", async () => {
      answers.checklist = checklist({
        apache: "own-shibboleth",
        idpEntityId: "",
        steps: [stepOf("apache", "done"), stepOf("install", "done")],
        instances: [instance()]
      });
      await open();
      // its Shibboleth is not chemOrc's to take off
      expect(screen.queryByRole("button", { name: "Take Shibboleth off" })).not.toBeInTheDocument();
      const step = (await screen.findByText("Switch the sign-in on in the ELN")).closest("details");
      const field = within(step).getByLabelText("ID of the user");
      expect(field.tagName).toBe("INPUT");
      await fireEvent.input(field, { target: { value: "persistent-id" } });
      expect(within(step).getByText(/Take the ID of the user from "persistent-id" instead of "eppn"/)).toBeInTheDocument();
    });

    it("uses selects with the other Apaches", async () => {
      await open();
      const step = (await screen.findByText("Switch the sign-in on in the ELN")).closest("details");
      expect(within(step).getByLabelText("ID of the user").tagName).toBe("SELECT");
    });

    it("shows once the Apache answers, when the instance has no entity ID yet", async () => {
      answers.checklist = checklist({
        apache: "own-shibboleth",
        steps: [stepOf("apache", "done"), stepOf("install", "done")],
        instances: [instance({ entityId: "", answersTo: "", metadataUrl: "" })]
      });
      await open();
      const step = (await screen.findByText("Register the instance with the IdP")).closest("details");
      expect(within(step).getByText("Shown once your Apache answers.")).toBeInTheDocument();
      expect(within(step).queryByRole("button", { name: /Copy the entity ID/ })).not.toBeInTheDocument();
    });
  });
});

describe("choosing the IdP's metadata file", () => {
  it("does nothing when the dialog gave no file", async () => {
    const settings = createSettingsState({ notify: { setLoading() {}, setError() {}, setSuccess() {} } });
    await expect(settings.shibbolethGuide.chooseIdpFile(undefined)).resolves.toBeUndefined();
    expect(settings.shibbolethGuide.idpFile).toEqual({ name: "", content: "" });
  });
});
