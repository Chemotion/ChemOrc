// The long explanation of a dialog, a guide or a panel sits in the (i) of its
// Lede; the line beside it says in a few words what it does.
import { render, screen } from "@testing-library/svelte";
import { describe, it, expect, vi } from "vitest";
import RestoreWizardModal from "./RestoreWizardModal.svelte";
import OidcGuide from "../OidcGuide.svelte";
import ServicesPanel from "../ServicesPanel.svelte";
import { createServiceSwitches } from "../../state/service-switches.svelte.js";

const tipOf = (name) => document.getElementById(screen.getByRole("button", { name }).getAttribute("aria-describedby")).textContent;

describe("Lede in dialogs, guides and panels", () => {
  it("the restore dialog", () => {
    render(RestoreWizardModal, { showRollbackModal: true, restoreStep: 1, selectedInstance: "x", instanceActions: {}, loading: false, rollbackSnapshots: [], restoreArchiveId: "" });
    expect(screen.getByText("Make a new instance from a snapshot. Nothing is overwritten.")).toBeInTheDocument();
    expect(tipOf("About Restoring")).toMatch(/never overwrites x/);
  });

  it("the OpenID Connect guide", () => {
    render(OidcGuide, { guide: { loading: false, loadError: "", guide: null, announcement: "", refresh: vi.fn() }, onClose: vi.fn() });
    expect(screen.getByText(/Let users sign in with an account elsewhere/)).toBeInTheDocument();
    expect(tipOf("About OpenID Connect sign-in")).toMatch(/can take days/);
  });

  it("the Services panel", () => {
    globalThis.fetch = vi.fn(() => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve([]) }));
    render(ServicesPanel, { switches: createServiceSwitches({ backendUrl: "", notify: {}, getInstance: () => "", restart: () => true }), instanceName: "testinst" });
    expect(screen.getByText("What the ELN uses beside itself, from this computer or from another server. A service opens for its version, settings and logs.")).toBeInTheDocument();
    expect(tipOf("About Changing a service version")).toMatch(/goes back to the image before/);
  });
});
