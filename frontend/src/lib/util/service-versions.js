// Per-service versions: the dashboard's side of `instance settings services
// list|enable|disable|address|version|rollback`. The server decides everything (the
// service matrix, the coupling of eln and worker, what may move); these
// helpers only turn GET /api/instances/:name/services into words.
import { instancePath, serverUrl } from "../state/api.js";

// stateText is a container's state in a few words.
export function stateText(runtime) {
  if (!runtime || !runtime.state) return "no container";
  return runtime.health ? `${runtime.state}, ${runtime.health}` : runtime.state;
}

// stateClass is the colour of a state: ok, warn or bad.
export function stateClass(runtime) {
  if (!runtime || !runtime.state) return "muted";
  if (runtime.health === "unhealthy" || runtime.state === "exited" || runtime.state === "dead") return "bad";
  if (runtime.health === "starting" || runtime.state === "restarting" || runtime.state === "created") return "warn";
  return "ok";
}

// describeUse says in a few words where the ELN gets a service ({source,
// address}).
export function describeUse(use) {
  if (use.source === "off") return "off";
  if (use.source === "here") return "on this computer";
  try {
    return `on ${new URL(use.address).host}`;
  } catch {
    return "on another server";
  }
}

// WHY_TEXTS are the reasons (image_why) for an image that is not simply the
// one the ELN release comes with.
const WHY_TEXTS = {
  pinned: "chosen for this instance",
  unsupported: "chosen for this instance, not a supported image",
  "pinned back": "the release's own image, chosen although it has a known problem",
  "known bad": "used because the release's own image has a known problem",
  "pin refused": "the image chosen for this instance can't be used"
};

// pinText says why a service runs its image; "" when it is the one the ELN
// release comes with, the usual case.
export function pinText(service) {
  const why = service?.image_why;
  if (!why || why === "default") return "";
  const text = WHY_TEXTS[why] || why;
  return service.image_reason ? `${text}: ${service.image_reason}` : text;
}

// otherOptions are the images a service may change to (not the one it runs).
export function otherOptions(service) {
  return (service?.options || []).filter((o) => o.relation !== "current");
}

// optionLabel is an option as the picker shows it.
export function optionLabel(option) {
  const notes = [option.product, option.relation].filter(Boolean);
  return notes.length ? `${option.image} (${notes.join(", ")})` : option.image;
}

// changeOutcome turns the answer of a version change or rollback into
// {ok, text}: the result's message, or the error (with "rolled back" when
// the service had to go back).
export function changeOutcome(ok, data) {
  if (ok) {
    const warnings = (data.warnings || []).join(" ");
    return { ok: true, text: [data.message, warnings].filter(Boolean).join(" ") };
  }
  return { ok: false, text: data.error || "The change failed." };
}

// parcelRequestUrl is where the parcel request of an instance for an ELN
// version is downloaded (`system maintain parcel request`): the file an
// air-gapped host carries to a connected machine.
export function parcelRequestUrl(instanceName, version) {
  const query = version ? `?eln_version=${encodeURIComponent(version)}` : "";
  return serverUrl(`${instancePath(instanceName, "parcel-request")}${query}`);
}

// parcelTargetLabel names a target of a parcel request ({version, upgrade}
// from GET .../parcel-request/targets): this chemOrc's version is for
// `parcel upgrade`; the version the instance runs now brings its images
// back (`parcel load`).
export function parcelTargetLabel(target) {
  return target.upgrade ? `ELN ${target.version} (for parcel upgrade)` : `ELN ${target.version} (runs now: load its images again)`;
}
