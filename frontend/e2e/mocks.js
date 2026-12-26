// Shared API route mocking for Playwright specs — mirrors the fetch-mock
// shapes used in src/App.test.js so behavior stays consistent between the
// jsdom (vitest) and real-browser (Playwright) suites. `state` is a plain
// mutable object the caller can adjust mid-test (e.g. flipping
// `state.instancesStatus` to 401) to drive state transitions.
// corebase.SchedulePeriods: the cron expression of each period of each job
export const SCHEDULE_PERIODS = {
  snapshot: { hourly: "0 * * * *", daily: "0 2 * * *", weekly: "0 2 * * 0", monthly: "0 2 1 * *" },
  archive: { hourly: "30 * * * *", daily: "0 3 * * *", weekly: "0 3 * * 0", monthly: "0 3 1 * *" },
  prune: { hourly: "45 * * * *", daily: "0 4 * * *", weekly: "0 4 * * 0", monthly: "0 4 1 * *" },
  prune_snapshot_remote: { hourly: "50 * * * *", daily: "15 4 * * *", weekly: "15 4 * * 0", monthly: "15 4 1 * *" },
  prune_archive_local: { hourly: "55 * * * *", daily: "30 4 * * *", weekly: "30 4 * * 0", monthly: "30 4 1 * *" },
  prune_archive_remote: { hourly: "58 * * * *", daily: "45 4 * * *", weekly: "45 4 * * 0", monthly: "45 4 1 * *" }
};
// core.SchedulePruneJobs and core.SchedulePruneDefaults, as a schedule answer carries them
export const PRUNE_TABLES = {
  pruneJobs: { "snapshot-local": "prune", "snapshot-remote": "prune_snapshot_remote", "archive-local": "prune_archive_local", "archive-remote": "prune_archive_remote" },
  pruneDefaults: { "snapshot-local": "daily", "snapshot-remote": "daily", "archive-local": "weekly", "archive-remote": "weekly" }
};
// noPrunes is a schedule's prunes with none on.
export const noPrunes = () => ({
  "snapshot-local": { enabled: false, cron: "" },
  "snapshot-remote": { enabled: false, cron: "" },
  "archive-local": { enabled: false, cron: "" },
  "archive-remote": { enabled: false, cron: "" }
});

// What GET .../env-settings answers: the settings of the .env form with the
// values in `state.envValues` (a small part of the server's catalogue).
export function envSettingsAnswer(values) {
  const v = (name) => values[name] ?? "";
  const set = (name) => name in values;
  const base = { on: "", off: "", set: false, value: "", hasValue: false, enabled: false };
  const one = (name, title, help, kind, more = {}) => ({
    ...base, name, title, help, kind, set: set(name), value: kind === "secret" ? "" : v(name), hasValue: v(name) !== "", ...more
  });
  return {
    groups: [
      {
        name: "accounts", title: "Accounts and sign-up", help: "Who can get an account in the ELN.",
        settings: [
          one("DEVISE_DISABLED_SIGN_UP", "People can create an account themselves", "On: the sign-in page has a link to register.", "switch",
            { on: "", off: "true", enabled: v("DEVISE_DISABLED_SIGN_UP") !== "true" })
        ]
      },
      {
        name: "mail", title: "E-mail", help: "The mail server the ELN sends its e-mails through.", testMail: true,
        settings: [
          one("SMTP_ADDRESS", "Mail server", "The name of the server that sends e-mails.", "text", { example: "smtp.example.org" }),
          one("SMTP_PORT", "Port", "Usually 587, or 25 inside an organisation.", "number", { min: 1, max: 65535, default: "25" }),
          one("SMTP_PASSWORD", "Password", "The password of that user.", "secret"),
          one("SMTP_AUTH", "How the ELN signs in", "Change it only when your mail server asks for it.", "choice",
            { choices: [{ value: "", label: "The usual way (plain)" }, { value: "plain", label: "Plain" }, { value: "login", label: "Login" }] })
        ]
      }
    ],
    managed: [{ name: "PUBLIC_URL", text: "The ELN's address. Change it with the instance's address." }],
    warnings: values.SMTP_PORT === "465" ? [{ name: "SMTP_PORT", text: "The ELN can't use port 465." }] : []
  };
}

// The guided Shibboleth setup at three points: "none" (nothing set up),
// "waiting" (the IdP is known, its people have not confirmed the
// registration) and "done" (registered, switched on, somebody signed in).
export const SHIBBOLETH_IDP = {
  entityId: "https://idp.example.org/idp",
  name: "Example University",
  signInAddresses: ["https://idp.example.org/sso"],
  scopes: ["example.org"],
  certificates: [{ name: "idp.example.org", until: "2031-05-01T00:00:00Z", daysLeft: 1600 }],
  warnings: ["It is valid until 2027-01-01 only."]
};

// the files and commands for an Apache of the institution
export const SHIBBOLETH_OWN = {
  folder: "/work/shibboleth",
  files: [
    { name: "shibboleth2.xml", text: "<SPConfig/>" },
    { name: "chemorc-testinst.conf", text: "ProxyPass / http://127.0.0.1:4000/" }
  ],
  hosts: [{ host: "eln.example.org", include: "Include /etc/apache2/chemorc/chemorc-testinst.conf", example: "<VirtualHost *:443>\n</VirtualHost>" }],
  commands: [
    { for: "Debian, Ubuntu", lines: "sudo apt install apache2 libapache2-mod-shib" },
    { for: "Red Hat, Rocky, Alma, Fedora", lines: "sudo dnf install httpd mod_ssl shibboleth" }
  ]
};

// apache: "" and "chemorc" (chemOrc's own), "own" or "own-shibboleth"
// opts: reg ("sent", "confirmed" or null: the note of the registration, where
// the point does not say), proxyTodo (the proxy step waits for the proxy to
// run), signInWaiting (the sign-in is saved and waits for a restart)
export function shibbolethChecklist(point, apache = "chemorc", opts = {}) {
  const known = point !== "none";
  const done = point === "done";
  const signIn = { enable: done, label: "Example University", uid: "eppn", email: "mail", first_name: "givenName", last_name: "sn" };
  const own = apache === "own" || apache === "own-shibboleth";
  const apacheStep = { key: "apache", title: "Choose the Apache the browsers reach", state: "done", text: own ? "It is your institution's own Apache." : "It is chemOrc's own one." };
  const idpStep = known
    ? { key: "idp", title: "Name your IdP", state: "done", text: "The proxy sends sign-ins to " + SHIBBOLETH_IDP.entityId + "." }
    : { key: "idp", title: "Name your IdP", state: "todo", text: "The people who run your institution's identity provider (IdP) have its metadata: an https address or a file." };
  const installStep = { key: "install", title: "Put the files into your Apache", state: done ? "done" : "todo", text: "Your Apache doesn't answer yet." };
  const steps = apache === "own-shibboleth" ? [apacheStep, installStep] : own ? [apacheStep, idpStep, installStep] : [apacheStep, { key: "proxy", title: "Prepare the reverse proxy", state: opts.proxyTodo ? "todo" : "done", text: opts.proxyTodo ? "The proxy is not running." : "Apache is running with HTTPS." }, idpStep];
  return {
    apache,
    elsewhere: false,
    own: own ? SHIBBOLETH_OWN : { folder: "", files: [], hosts: [], commands: [] },
    contactHelp: "The error page names this address.",
    keyBitsDefault: 3072,
    keyBitsAllowed: [2048, 3072],
    configured: known,
    idpMetadata: known ? "https://idp.example.org/md" : "",
    idpEntityId: known ? SHIBBOLETH_IDP.entityId : "",
    contact: "",
    attributes: ["eppn", "mail", "givenName", "sn", "pairwise-id", "subject-id", "displayName"],
    steps,
    instances: [
      {
        name: "testinst",
        address: "https://eln.example.org",
        entityId: "https://eln.example.org/shibboleth",
        answersTo: "https://eln.example.org/Shibboleth.sso/SAML2/POST",
        metadataUrl: "https://eln.example.org/Shibboleth.sso/Metadata",
        appId: "testinst",
        mailSubject: "Registration of a SAML 2 service provider: eln.example.org",
        mailBody: "Hello,\n\nwe run a Chemotion ELN at https://eln.example.org. Please register it as a SAML 2 service provider.\n\nThank you and best regards\n",
        registration: opts.reg !== undefined ? (opts.reg ? { state: opts.reg, since: "2026-12-01", as: "x" } : null) : known ? { state: done ? "confirmed" : "sent", since: "2026-12-01", as: "x" } : null,
        signIn,
        signInRead: true,
        otherSignIns: ["openid_connect"],
        accounts: done ? 4 : 0,
        steps: [
          done
            ? { key: "register", title: "Register the instance with the IdP", state: "done", text: "Registered, as you noted on 2026-12-01." }
            : known
              ? { key: "register", title: "Register the instance with the IdP", state: "waiting", text: "Sent on 2026-12-01. The answer can take some days." }
              : { key: "register", title: "Register the instance with the IdP", state: "todo", text: "This comes after the proxy knows your IdP." },
          done
            ? { key: "sign-in", title: "Switch the sign-in on in the ELN", state: "done", text: 'The start page has the button "Login with Example University".' }
            : { key: "sign-in", title: "Switch the sign-in on in the ELN", state: opts.signInWaiting ? "waiting" : "todo", text: "The ELN shows no Shibboleth button yet. It has to be switched on and the instance restarted." },
          done
            ? { key: "test", title: "Try it", state: "done", text: "4 accounts have signed in with Shibboleth." }
            : { key: "test", title: "Try it", state: "todo", text: "This comes after the ELN shows its button." }
        ]
      }
    ]
  };
}

// The guided OpenID Connect sign-in at three points: "none" (nothing saved),
// "waiting" (saved, the instance not restarted yet) and "done" (the button
// is there, somebody signed in). The client secret is never in an answer.
export function oidcGuide(point) {
  const saved = point !== "none";
  const done = point === "done";
  const signIn = saved
    ? { enable: true, label: "Example Login", issuer: "https://login.example.org/realms/main", clientId: "eln", hasSecret: true }
    : { enable: false, label: "OpenID Connect", issuer: "", clientId: "", hasSecret: false };
  const step = (key, title, state, text) => ({ key, title, state, text });
  return {
    scopes: "openid email profile",
    defaultLabel: "OpenID Connect",
    instances: [
      {
        name: "testinst",
        address: "https://eln.example.org",
        up: true,
        redirectUri: "https://eln.example.org/users/auth/openid_connect/callback",
        mailSubject: "Registration of an OpenID Connect client: eln.example.org",
        mailBody: "Hello,\n\nwe run a Chemotion ELN at https://eln.example.org. Please register it as an OpenID Connect client.\n\nThank you and best regards\n",
        signIn,
        otherSignIns: ["shibboleth"],
        accounts: done ? 2 : 0,
        steps: [
          step("address", "Give the instance an https address", "done", "The provider sends users back to https://eln.example.org/users/auth/openid_connect/callback."),
          saved ? step("register", "Register the ELN with the provider", "done", "A client ID and a client secret are saved in the ELN.") : step("register", "Register the ELN with the provider", "todo", "Send the people who run the provider the text below."),
          done
            ? step("sign-in", "Switch the sign-in on in the ELN", "done", 'The start page has the button "Login with Example Login".')
            : saved
              ? step("sign-in", "Switch the sign-in on in the ELN", "waiting", "The setting is saved. Restart the instance: the ELN reads it only when it starts.")
              : step("sign-in", "Switch the sign-in on in the ELN", "todo", "The ELN shows no OpenID Connect button yet."),
          done ? step("test", "Try it", "done", "2 accounts have signed in with OpenID Connect.") : step("test", "Try it", "todo", "This comes after the ELN shows its button.")
        ]
      }
    ]
  };
}

export function defaultState() {
  return {
    // the variables of the instance's .env
    envValues: { SMTP_ADDRESS: "smtp.example.org", SMTP_PASSWORD: "secret", MY_OWN: "x" },
    instancesStatus: 200,
    proxyStatus: "Stopped",
    // set once a proxy configuration has been saved
    proxyConfigured: false,
    dozzleStatus: "Stopped",
    validToken: "acid-zoom-crane-jolt",
    spectraEnabled: false,
    // spectra.yml is a structured config kind: chem_orc.yml holds its keys,
    // edited one at a time through /api/instances/:name/config/spectra
    spectraConfig: { host: "spectra", port: 5000 },
    remoteOperationActive: false,
    remoteOperationName: "reset",
    // where the archives are: "" is the instance's folder; locationOthers
    // makes the first save ask whether the archives there may be taken over
    archiveLocation: "",
    locationOthers: ["other-12345"],
    locationCalls: [],
    // the recovery of a whole site: what a scan finds, and what a run answers
    recoverySources: [
      {
        givenName: "main", address: "http://localhost:4000", retired: false, recoverable: true, reason: "",
        describe: "main (main-1a2b3c4d): 2 full snapshot(s), newest 2026-12-01 10:00; at http://localhost:4000; with a backup schedule",
        sets: [
          { stamp: "20261201-100000", label: "taken 2026-12-01 10:00, ELN 4.0.2", time: "2026-12-01T10:00:00Z" },
          { stamp: "20261130-100000", label: "taken 2026-11-30 10:00, ELN 4.0.2", time: "2026-11-30T10:00:00Z" }
        ],
        archiveLocation: "", missingKeys: [], hasSchedule: true, hasBackupsToCopy: true, existsHere: false
      },
      {
        givenName: "bench", address: "", retired: false, recoverable: true, reason: "", describe: "bench (bench-0f0f0f0f): an archive",
        sets: [], archiveLocation: "", missingKeys: [], hasSchedule: false, hasBackupsToCopy: true, existsHere: false
      },
      {
        givenName: "old", address: "", retired: true, recoverable: true, reason: "", describe: "old (retired) (old-1): an archive",
        sets: [], archiveLocation: "", missingKeys: [], hasSchedule: false, hasBackupsToCopy: true, existsHere: false
      },
      {
        givenName: "testinst", address: "", retired: false, recoverable: false, reason: "this machine already has an instance testinst",
        describe: "testinst (testinst-1): a chemCLI 0.2 backup", sets: [], archiveLocation: "", missingKeys: [], hasSchedule: false, hasBackupsToCopy: false, existsHere: true
      }
    ],
    recoveryCanAdopt: true,
    recoveryFailed: [],
    schedule: {
      supported: true,
      snapshotEnabled: true,
      snapshotCron: "0 2 * * *",
      snapshotVerify: false,
      archiveEnabled: false,
      archiveCron: "0 3 * * *",
      prunes: noPrunes()
    },
    address: "http://localhost:4000",
    privileges: "standard",
    networks: "shared",
    instanceStatus: "Up"
  };
}

export async function mockApi(page, state) {
  state.calls = state.calls || [];
  state.clientLog = state.clientLog || [];
  state.unknown = state.unknown || [];
  state.overrides = state.overrides || {};
  await page.route("**/api/**", async (route) => {
    const url = new URL(route.request().url());
    // the dashboard encodes path segments (an email holds "@", "+", "%")
    const path = decodeURIComponent(url.pathname);
    const method = route.request().method();
    const json = (body, status = 200) =>
      route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });

    // what the page sent: parsed body (JSON, else the raw text) and query
    const raw = route.request().postData();
    let body = null;
    if (raw) {
      try {
        body = JSON.parse(raw);
      } catch (e) {
        body = raw;
      }
    }
    if (path === "/api/system/client-log") {
      state.clientLog.push(body);
      return json({ status: "logged" });
    }
    state.calls.push({ method, path, query: url.search, body });

    // a test's own answer to one request wins over the defaults; a function
    // gets the request and returns { status, json | text, headers } or a
    // plain object (answered as JSON, 200)
    const own = state.overrides[`${method} ${path}`];
    if (own !== undefined) {
      const answer = typeof own === "function" ? await own({ body, query: url.searchParams, state, method, path }) : own;
      if (answer && answer.__answer) {
        const status = answer.status || 200;
        if (answer.text !== undefined) {
          return route.fulfill({ status, contentType: "text/plain", body: answer.text, headers: answer.headers });
        }
        return route.fulfill({ status, contentType: "application/json", body: JSON.stringify(answer.json ?? {}), headers: answer.headers });
      }
      return json(answer ?? {});
    }
    // a request the mocks do not know is recorded and answered 501; the
    // fixture of fixtures.js fails the test on it
    const unknown = () => {
      state.unknown.push(`${method} ${path}${url.search}`);
      return json({ error: `unmocked request ${method} ${path}` }, 501);
    };

    if (path === "/api/auth/exchange") {
      const body = route.request().postDataJSON();
      return json({}, body?.token === state.validToken ? 200 : 401);
    }
    if (path === "/api/shutdown") {
      return json({ status: "shutting down" });
    }
    if (path === "/api/instances") {
      return json(["testinst"], state.instancesStatus);
    }
    if (path === "/api/instances/selected/name") {
      return json({ selected: "testinst" });
    }
    if (path === "/api/instances/testinst") {
      return json({ status: state.instanceStatus });
    }
    if (path === "/api/instances/testinst/users/user1@example.com/unlock") {
      return json({ message: "unlocked" });
    }
    if (path === "/api/instances/testinst/users/user1@example.com") {
      if (method === "DELETE") return json({ message: "deleted" });
      return json({ firstname: "Max", lastname: "Mustermann", abbreviation: "MM", type: "Person" });
    }
    if (path === "/api/instances/testinst/users") {
      if (method === "POST") return json({ message: "created" });
      return json(["user1@example.com"]);
    }
    if (path === "/api/system/info") {
      return json({
        cliVersion: "3.1.2",
        cpuCores: 8,
        os: "linux",
        arch: "amd64",
        dockerVersion: "20.10.12",
        dockerMode: "root",
        disk: { total: "100.0 GiB", free: "50.0 GiB" },
        memory: { total: "16.0 GiB", free: "8.0 GiB" },
        cronFailures: state.cronFailures || [],
        localAddress: "http://localhost",
        defaultAdmin: { email: "eln-admin@example.org" }
      });
    }
    if (path === "/api/system/chemorc-update" && method === "GET") {
      return json({ current: "3.1.2", latest: "3.1.2", available: false, airgapped: false, checkFailed: false });
    }
    if (path === "/api/system/optional-services") {
      return json([
        { name: "spectra", purpose: "Shows spectra and predicts NMR spectra" },
        { name: "pdftext", purpose: "Reads the text of safety data sheets (PDF)" }
      ]);
    }
    if (/^\/api\/instances\/[^/]+\/setup$/.test(path)) {
      return json(state.setup || { state: "none", start: false });
    }
    if (path === "/api/system/compose-sources") {
      return json({
        default: "embedded",
        sources: [
          { kind: "built-in", value: "embedded", version: "4.0.2", label: "ELN 4.0.2 — built into this chemOrc (no download)", selectable: true },
          { kind: "own", label: "A compose file of your own (path or URL)", selectable: true }
        ]
      });
    }
    if (path === "/api/instances/testinst/backup/external/exists") {
      return json({ exists: false });
    }
    if (path === "/api/instances/testinst/restart" && method === "POST") {
      const lines = [
        "Starting containers...",
        "eln: restarted",
        `{"status":"success","message":"Instance restarted successfully"}`
      ];
      return route.fulfill({ status: 200, contentType: "text/plain", body: lines.join("\n") + "\n" });
    }
    if (path === "/api/instances/testinst/backups" && method === "GET" && url.searchParams.get("type") === "remote-snapshot") {
      return json([{ id: "feedface01", stamp: "20261210-050000", time: "2026-12-10T05:00:00Z", full: true, keep: true, reason: "newest", elnVersion: "4.0.2" }]);
    }
    if (path === "/api/instances/testinst/backups" && method === "GET" && url.searchParams.get("type") === "remote-archive") {
      return json([{ id: "c0ffee0123456789", time: "2026-12-10T03:30:00Z", hostname: "chemorc-testinst-12345", keep: true, reason: "newest" }]);
    }
    if (path === "/api/instances/testinst/backups" && method === "GET") {
      return json([
        { timestampStr: "2026-01-01 02:00:00", elnVersion: "1.0", keep: true, reason: "within retention" }
      ]);
    }
    if (path.startsWith("/api/instances/testinst/backups/folder")) {
      // the folder on this computer of each kind; a move is confirmed first
      const posted = method === "POST" ? route.request().postDataJSON() : null;
      const kind = url.searchParams.get("kind") || (posted && posted.kind) || "archive";
      const own = `/work/instances/testinst-12345/${kind === "snapshot" ? "backup" : "archive"}`;
      state.folders = state.folders || {};
      const folder = () => ({ kind, folder: state.folders[kind] || own, default: own, chosen: !!state.folders[kind], bytes: 1536, size: "1.5 KiB", network: "" });
      if (method === "GET") return json(folder());
      const to = posted.path || own;
      const change = { kind, from: folder().folder, to, default: !posted.path, entries: 3, bytes: 1536, size: "1.5 KiB", warnings: [], message: `This moves 1.5 KiB (3 files and folders) of the ${kind}s of testinst from ${folder().folder} to ${to}.` };
      if (path.endsWith("/check")) return json(change);
      if (!posted.move) return json({ error: change.message, confirm: "move", change }, 409);
      state.folders[kind] = posted.path;
      return json({ folder: folder(), change });
    }
    if (path.startsWith("/api/instances/testinst/backups/location")) {
      // the snapshots and the archives each have a place (?kind= or the
      // body's kind; the archives are the default)
      const posted = method === "POST" ? route.request().postDataJSON() : null;
      const kind = url.searchParams.get("kind") || (posted && posted.kind) || "archive";
      const snap = kind === "snapshot";
      const where = () => (snap ? state.snapshotLocation || "" : state.archiveLocation);
      const place = () => ({
        kind,
        location: where(),
        local: snap ? !!state.snapshotLocal : !!state.archiveLocal,
        folder: snap ? "/work/instances/testinst-12345/backup" : "/work/instances/testinst-12345/archive",
        set: where() ? ["AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY"] : [],
        hasKeyFile: false,
        folderArchives: !snap && !!state.archiveLocation && !state.archiveLocal,
        backends: [
          {
            scheme: "s3",
            title: "S3 storage",
            example: "s3:https://s3.example.org/my-bucket/my-eln",
            variables: [
              { name: "AWS_ACCESS_KEY_ID", label: "Access Key ID", required: true, hint: "AWS, MinIO, Backblaze B2 or Wasabi: the key ID." },
              { name: "AWS_SECRET_ACCESS_KEY", label: "Secret Access Key", secret: true, required: true, hint: "Shown once when the key is created." }
            ]
          },
          { scheme: "sftp", title: "SFTP server", example: "sftp://backup@server.example.org//backups/eln", keyFile: "The private SSH key", keyFileRequired: true, variables: [] }
        ]
      });
      const body = posted;
      state.locationCalls.push({ method, path, body });
      if (method === "GET") return json(place());
      if (method === "DELETE") {
        // kept only there, the backups there are the only copies: the
        // request must say it leaves them
        if (where() && !(snap ? state.snapshotLocal : state.archiveLocal) && url.searchParams.get("leaveOnlyCopies") !== "true") {
          return json({ error: `The ${kind}s of testinst are kept only at ${where()}: those are the only copies.`, confirm: "leaveOnlyCopies" }, 409);
        }
        if (snap) state.snapshotLocation = "";
        else state.archiveLocation = "";
        return json(place());
      }
      if (path.endsWith("/local")) {
        if (snap) state.snapshotLocal = body.local;
        else state.archiveLocal = body.local;
        return json(place());
      }
      if (path.endsWith("/test")) {
        return json({ exists: true, archives: 3, others: state.locationOthers, message: "The location answers. It holds 3 archive(s), and the password opens them." });
      }
      if (state.locationOthers.length && !body.takeOver) {
        return json({ error: "the location holds the archives of another instance", confirm: "takeOver", others: state.locationOthers }, 409);
      }
      if (snap) {
        state.snapshotLocation = body.location;
        state.snapshotLocal = !!body.local;
      } else {
        state.archiveLocation = body.location;
        state.archiveLocal = !!body.local;
      }
      return json({ place: place(), check: { exists: true, archives: 3, others: state.locationOthers, message: "ok" } });
    }
    if (path === "/api/system/recovery/storages" && method === "GET") {
      return json({
        backends: [
          { scheme: "s3", title: "S3 storage", example: "s3:https://s3.example.org/my-bucket/my-eln", variables: [{ name: "AWS_SECRET_ACCESS_KEY", label: "Secret Access Key", secret: true, required: true }] }
        ]
      });
    }
    if (path === "/api/system/recovery/scan" && method === "POST") {
      return json({ sources: state.recoverySources, canAdoptInstallation: state.recoveryCanAdopt });
    }
    if (path === "/api/system/recovery/run" && method === "POST") {
      const outcomes = body.instances.map((name) =>
        state.recoveryFailed.includes(name)
          ? { name, ok: false, error: "port 4000 of http://localhost:4000 is taken by another instance of this work folder", from: "", address: "", warnings: [], backupsCopied: false, scheduleRecreated: false }
          : { name, ok: true, error: "", from: "snapshot 20261201-100000", address: "http://localhost:4000", warnings: [], backupsCopied: body.copyBackups, scheduleRecreated: body.recreateSchedules }
      );
      return json({ outcomes, failed: outcomes.filter((o) => !o.ok).length });
    }
    if (path === "/api/instances/testinst/backups/verify" && method === "GET") {
      // the recorded results of the last verifications, by key
      return json(state.verifyRecords || {});
    }
    if (path === "/api/instances/testinst/backups/schedule") {
      if (method === "POST") {
        state.schedule = body;
        return json({ status: "success" });
      }
      return json({ ...state.schedule, periods: SCHEDULE_PERIODS, ...PRUNE_TABLES });
    }
    if (path === "/api/instances/testinst/services/sources") {
      const { services } = route.request().postDataJSON();
      if (services.spectra) state.spectraEnabled = services.spectra.source === "here";
      return json({ services });
    }
    if (path === "/api/instances/testinst/services/spectra/source") {
      const { source, address } = route.request().postDataJSON();
      state.spectraEnabled = source === "here";
      return json({ source, address });
    }
    if (path === "/api/system/help-links") {
      return json({ gettingStarted: "https://docs.example.org/start", elnDocs: "https://docs.example.org/eln", chemOrcDocs: "https://docs.example.org/chemorc", helpdesk: "https://help.example.org" });
    }
    if (path === "/api/instances/testinst/services") {
      return json([
        { name: "eln", enabled: true, source: "here" },
        { name: "spectra", enabled: state.spectraEnabled, source: state.spectraEnabled ? "here" : "off", runtime: { state: state.spectraEnabled ? "running" : "" }, optional: true, file: "config/spectra.yml", purpose: "Shows spectra and predicts NMR spectra" }
      ]);
    }
    if (path === "/api/instances/testinst/config/spectra") {
      if (method === "POST") {
        const body = route.request().postDataJSON();
        state.spectraConfig = { ...state.spectraConfig, [body.key]: body.value };
        return json({ changed: true, wasRunning: false });
      }
      if (method === "DELETE") {
        const rest = { ...state.spectraConfig };
        delete rest[url.searchParams.get("key")];
        state.spectraConfig = rest;
        return json({ changed: true, wasRunning: false });
      }
      return json(state.spectraConfig);
    }
    if (path.startsWith("/api/instances/testinst/configs/file")) {
      if (method === "POST") return json({ message: "Configuration saved successfully" });
      if (method === "DELETE") return json({ message: "Configuration deleted successfully" });
      return json({ content: "production:\n  host: spectra\n" });
    }
    if (path === "/api/instances/testinst/configs") {
      return json([
        { name: "config/spectra.yml", kind: "spectra", exists: true, template: "production:\n  # spectra\n" },
        { name: ".env", kind: "env", exists: false, purpose: "Environment settings of the ELN" },
        { name: "welcome-message.md", kind: "", exists: true, purpose: "Text on the ELN's start page, written in Markdown", note: "Anyone who can open the start page sees this text. New users also get it by e-mail." }
      ]);
    }
    if (path === "/api/instances/testinst/address") {
      if (method === "POST") {
        const changed = body.address !== state.address;
        state.address = body.address;
        return json({ address: state.address, changed, restartNeeded: changed && state.instanceStatus === "Up", message: `Address set to ${state.address}.` });
      }
      return json({ address: state.address, routed: !!state.proxyConfigured && !state.noProxy, noProxy: !!state.noProxy });
    }
    if (path === "/api/instances/testinst/proxy-routing" && method === "POST") {
      const changed = !!state.noProxy === !!body.routed;
      state.noProxy = !body.routed;
      return json({ address: state.address, routed: body.routed, noProxy: state.noProxy, changed, restartNeeded: changed && state.instanceStatus === "Up", message: "Saved." });
    }
    if (path === "/api/system/overview") {
      return json([{ name: "testinst", status: state.instanceStatus, elnVersion: "4.0.2", address: state.address, services: [{ name: "spectra", source: state.spectraEnabled ? "here" : "off" }] }]);
    }
    if (path === "/api/instances/testinst/health") {
      return json(state.health || { up: true, running: 9, services: 9, jobs: { waiting: 0, running: 0, failingCount: 0 }, users: { active: 5, total: 12, months: 6 }, problems: [] });
    }
    if (path === "/api/instances/testinst/privileges") {
      if (method === "POST") {
        const changed = body.level !== state.privileges;
        state.privileges = body.level;
        return json({ level: state.privileges, services: [], adminKeys: [], warnings: [], changed, restartNeeded: changed && state.instanceStatus === "Up", message: `Privileges set to ${body.level}.` });
      }
      return json({ level: state.privileges, services: [], adminKeys: [], warnings: [] });
    }
    if (path === "/api/instances/testinst/networks") {
      if (method === "POST") {
        const changed = body.mode !== state.networks;
        state.networks = body.mode;
        return json({ mode: state.networks, changed, restartNeeded: changed && state.instanceStatus === "Up", message: `Networks set to ${body.mode}.` });
      }
      return json({ mode: state.networks });
    }
    if (path === "/api/instances/testinst/backups/encryption") {
      return json({ enabled: false, algorithm: "", recipient: "", keyId: "", keyStored: false, keyFile: "", format: "age", warning: "Lose the key and the encrypted backups are unreadable." });
    }
    if (path === "/api/instances/testinst/backups/retention") {
      return json({
        retention: { keepDays: 7, keepWeekly: 4, keepMonthly: 6 },
        defaults: { keepDays: 7, keepWeekly: 4, keepMonthly: 6 },
        weeklyUntilDays: 35
      });
    }
    if (path === "/api/system/backups/schedule") {
      return json({
        supported: true,
        snapshotEnabled: false,
        snapshotCron: "",
        snapshotVerify: false,
        archiveEnabled: false,
        archiveCron: "",
        prunes: noPrunes(),
        periods: SCHEDULE_PERIODS,
        ...PRUNE_TABLES
      });
    }
    if (path === "/api/system/telemetry") {
      return json({
        state: { enabled: false, airgapped: false, endpointSet: true, installId: "", lastSent: "", failures: 0, askedVersion: "", scheduleSupported: true, scheduleInstalled: false, keyAlg: "", testInstall: false },
        preview: { body: "{}", note: "", example: true },
        privacyUrl: "https://example.org/privacy",
        registerAvailable: false
      });
    }
    if (path === "/api/system/alerts") {
      return json({ status: { mail: null, hasPassword: false, webhook: false, webhookHost: "", airgapped: false } });
    }
    if (path === "/api/system/onboarding") {
      return json({ status: "success", message: "", onboarding: { show: false, offer: false, airgapped: false, welcome: "", firstInstance: "", steps: [] } });
    }
    if (path === "/api/system/known-bad-images/clear") {
      return json({ status: "cleared" });
    }
    if (path === "/api/system/cron-failures/clear") {
      return json({ status: "cleared" });
    }
    if (path === "/api/instances/testinst/config/env") {
      return json(state.envValues);
    }
    if (path === "/api/instances/testinst/config/env/image-keys") {
      return json({ keys: [] });
    }
    if (path === "/api/instances/testinst/env-settings/test-mail" && method === "POST") {
      return json({ message: `The mail server accepted the e-mail to ${body.to}.` });
    }
    if (path === "/api/instances/testinst/env-settings") {
      if (method === "POST") {
        state.envValues = { ...state.envValues, ...body.values };
        return json({ changed: true, wasRunning: false, settings: envSettingsAnswer(state.envValues) });
      }
      return json(envSettingsAnswer(state.envValues));
    }
    if (path === "/api/instances/testinst/config/spectra/sections") {
      return json({ shared: {}, production: state.spectraConfig });
    }
    if (path === "/api/instances/testinst/config/spectra/image-keys") {
      return json({ keys: ["host", "port"], shared: [], production: ["host", "port"] });
    }
    if (path === "/api/instances/testinst/logs") {
      return json({ service: url.searchParams.get("service") || "all", logs: "eln  | started\n" });
    }
    if (path === "/api/workspace/files") {
      return json([{ path: "chem_orc.log", isDir: false, size: 123 }]);
    }
    if (path === "/api/operations/current") {
      return json({ active: state.remoteOperationActive, operation: state.remoteOperationName, ...state.operationDetails });
    }
    if (path === "/api/operations/current/cancel-pull") {
      state.cancelledPulls = (state.cancelledPulls || 0) + 1;
      return json({ cancelled: true });
    }
    if (path === "/api/instances/testinst/ping") {
      return json({ ping: "pong" });
    }
    if (path === "/api/system/sign-in/shibboleth") {
      return json(shibbolethChecklist(state.shibboleth || "none", state.shibbolethApache || "chemorc", { reg: state.shibbolethReg, proxyTodo: state.shibbolethProxyTodo, signInWaiting: state.shibbolethSignInWaiting }));
    }
    if (path === "/api/system/sign-in/shibboleth/apache") {
      state.shibbolethApache = body?.apache;
      return json({ restartInstances: body?.apache === "own" ? ["testinst"] : [] });
    }
    if (path === "/api/system/sign-in/shibboleth/off") {
      state.shibboleth = "none";
      return json({ stillOn: ["testinst"] });
    }
    if (path === "/api/system/sign-in/shibboleth/idp/check") {
      const given = JSON.stringify(body);
      if (given.includes("federation")) {
        return json({ error: "this IdP metadata can't be used: it describes 2412 identity providers, as a federation's file does. Ask for the metadata of your institution's IdP alone" }, 400);
      }
      return json(SHIBBOLETH_IDP);
    }
    if (path === "/api/system/sign-in/shibboleth/idp") {
      state.shibboleth = "waiting";
      return json({ idp: SHIBBOLETH_IDP, restartInstances: [] });
    }
    if (path === "/api/instances/testinst/sign-in/shibboleth/registration") {
      if (state.shibbolethReg !== undefined) {
        // the note alone: the IdP stays known
        state.shibbolethReg = body?.state || null;
        return json({ status: "success" });
      }
      state.shibboleth = body?.state === "confirmed" ? "done" : body?.state === "sent" ? "waiting" : "none";
      return json({ status: "success" });
    }
    if (path === "/api/instances/testinst/sign-in/shibboleth") {
      return json({ changed: true });
    }
    if (path === "/api/instances/testinst/sign-in/shibboleth/check") {
      return json({ checks: [{ title: "The IdP's metadata", ok: true, text: "It describes Example University." }, { title: "The button in the ELN", ok: false, text: "the ELN shows none. Switch the sign-in on and restart the instance" }] });
    }
    if (path === "/api/instances/testinst/sign-in/shibboleth/app-id") {
      return json({ status: "success" });
    }
    if (path === "/api/system/sign-in/oidc") {
      return json(oidcGuide(state.oidc || "none"));
    }
    if (path === "/api/instances/testinst/sign-in/oidc") {
      if (String(body?.issuer || "").startsWith("http://")) {
        return json({ error: "the issuer has to be an https address: the provider's keys and your users' data travel there" }, 400);
      }
      state.oidc = "waiting";
      return json({ changed: true });
    }
    if (path === "/api/instances/testinst/sign-in/oidc/disable") {
      state.oidc = "none";
      return json({ changed: true });
    }
    if (path === "/api/instances/testinst/sign-in/oidc/test") {
      return json({ checks: [{ title: "The provider's description", ok: true, text: "The provider at login.example.org describes itself as the ELN needs it." }, { title: "The button in the ELN", ok: false, text: "the ELN shows none. Switch the sign-in on and restart the instance" }] });
    }
    if (path === "/api/instances/testinst/parcel-request/targets") {
      return json({ targets: [] });
    }
    if (path === "/api/system/address-check" && method === "POST") {
      const a = String(body.address || "");
      const publicHost = !/^(https?:\/\/)?(localhost|127\.0\.0\.1)([:/]|$)/i.test(a);
      return json(/\s/.test(a) ? { ok: false, reason: "The address must not contain spaces." } : { ok: true, reason: "", publicHost });
    }
    if (path === "/api/system/proxy/status") {
      return json({ status: state.proxyStatus, defaultSSLEmail: "default@example.com", ...(state.proxyConfigured ? { configured: { proxyType: "nginx", httpPort: 80, httpsPort: 443, sslType: "none" } } : {}) });
    }
    if (path === "/api/system/proxy/start") {
      state.shibbolethProxyTodo = false;
      state.proxyStatus = "Running";
      return json({ message: "started" });
    }
    if (path === "/api/system/proxy/stop") {
      state.proxyStatus = "Stopped";
      return json({ message: "stopped" });
    }
    if (path === "/api/system/proxy/remove") {
      state.proxyConfigured = false;
      return json({ status: "success", restartInstances: [] });
    }
    if (path === "/api/system/proxy/configure") {
      state.proxyConfigured = true;
      return json({ message: "configured" });
    }
    if (path === "/api/system/dozzle/status") {
      return json({ status: state.dozzleStatus, defaultPort: 24367, port: 24367, path: "/dozzle/" });
    }
    if (path === "/api/system/goaccess/status") {
      return json({ status: "Not Configured", defaultPort: 24368, port: 0, path: "/goaccess/", anonymize: true });
    }
    if (path === "/api/system/glances/status") {
      return json({ status: "Not Configured", defaultPort: 24369, port: 0, path: "/glances/", limited: false });
    }
    if (path === "/api/system/log") {
      state.logQueries = [...(state.logQueries || []), url.search];
      if (url.searchParams.get("run") === "1a2b3c4d") {
        return json({
          entries: [{ level: "error", message: "snapshot failed", fields: {}, line: "2026-12-09 03:00:00 ERR snapshot failed run=1a2b3c4d op=5e6f7a" }],
          count: 1,
          truncated: false
        });
      }
      if (url.searchParams.get("run")) return json({ entries: [], count: 0, truncated: false });
      return json({
        entries: [{ level: "info", message: "chemOrc started", fields: {}, line: "2026-12-09 10:00:00 INF chemOrc started" }],
        count: 1,
        truncated: false
      });
    }
    if (path === "/api/system/addresses") {
      return json({
        addresses: [
          { host: "pubchem.ncbi.nlm.nih.gov", who: "eln", for: "names, CAS numbers and safety data of molecules", without: "no look-up of molecules in PubChem" },
          { host: "api.github.com", who: "chemorc", for: "the check for a new chemOrc", without: "no notice of a new chemOrc" }
        ],
        airgapped: false
      });
    }
    if (path === "/api/system/addresses/test") {
      return json({
        addresses: [
          { host: "pubchem.ncbi.nlm.nih.gov", who: "eln", for: "names", without: "no look-up", status: "reachable", text: "answered with HTTP 200", from: "the ELN's container" },
          { host: "api.github.com", who: "chemorc", for: "update check", without: "no notice", status: "blocked", text: "name not found", from: "this machine" }
        ],
        summary: "1 reachable, 1 blocked or not reachable, 0 with a certificate that is not the host's own, 0 to try in a browser, 0 not tested"
      });
    }
    if (path === "/api/system/credentials/kept") {
      return json({ kept: [], credentials: { exists: false, unsaved: false, version: "", filename: "chem_orc.credentials", warning: "" } });
    }
    if (path === "/api/system/history") {
      if (state.historyEntries) return json({ enabled: true, repoExists: true, entries: state.historyEntries });
      return json({ enabled: false, repoExists: false, entries: [] });
    }
    if (path === "/api/system/cleanup/stale") {
      return json([]);
    }
    if (path === "/api/system/cleanup/images") {
      return json({ tracked: [], untracked: [], kept: [] });
    }
    if (path.startsWith("/api/workspace/file")) {
      if (method === "POST") return json({ message: "File saved successfully" });
      return json({ path: "chem_orc.log", content: "line one\nline two\n" });
    }
    return unknown();
  });
}

// The answer of a streamed operation (the instance's power, reset, removal,
// creation): the output lines, then the closing {"status": ...} line.
export function streamOk(message, lines = [], data = {}) {
  const end = JSON.stringify({ status: "success", message, ...data });
  return { __answer: true, text: [...lines, end].join("\n") + "\n" };
}

// A streamed operation that ends in failure: the closing line says "error".
export function streamFail(message, lines = []) {
  const end = JSON.stringify({ status: "error", message });
  return { __answer: true, text: [...lines, end].join("\n") + "\n" };
}

// The error answer of the API (marten's c.BadRequest, c.ServerError, ...).
export function apiError(status, message, extra = {}) {
  return reply(status, { error: message, ...extra });
}

// An answer with a status of its own: the plain objects a test hands to
// app.on() are JSON bodies with status 200.
export function reply(status, json) {
  return { __answer: true, status, json };
}
