// The ways out of the small confirmation modals: the × of the card, and the
// Cancel / Not Now / Close buttons. Each closes the modal and starts nothing.
import { render, screen, fireEvent } from "@testing-library/svelte";
import { describe, it, expect, vi } from "vitest";
import AddressRestartModal from "./AddressRestartModal.svelte";
import CommandLogModal from "./CommandLogModal.svelte";
import ConfigDeleteModal from "./ConfigDeleteModal.svelte";
import ConfigRestartModal from "./ConfigRestartModal.svelte";
import DeleteUserModal from "./DeleteUserModal.svelte";
import DuplicateInstanceModal from "./DuplicateInstanceModal.svelte";
import NetworksRestartModal from "./NetworksRestartModal.svelte";
import NewInstanceModal from "./NewInstanceModal.svelte";
import PrivilegesRestartModal from "./PrivilegesRestartModal.svelte";
import ProxyOtherContainersModal from "./ProxyOtherContainersModal.svelte";
import RemoveInstanceModal from "./RemoveInstanceModal.svelte";
import ResetConfirmModal from "./ResetConfirmModal.svelte";
import ResetTwoFactorModal from "./ResetTwoFactorModal.svelte";
import RestoreBackupModal from "./RestoreBackupModal.svelte";
import RestoreWizardModal from "./RestoreWizardModal.svelte";

const user = { email: "a@example.org", name: "A", abbreviation: "AB" };
const none = () => ({ performAction: vi.fn(), deleteUser: vi.fn(), resetTwoFactor: vi.fn() });

// the bindable flag each modal closes by
const cases = [
  ["Address restart", AddressRestartModal, () => ({ showAddressRestartModal: true, selectedInstance: "x", instanceActions: none() }), "Not Now"],
  ["Config delete", ConfigDeleteModal, () => ({ showConfigDeleteConfirmModal: true, selectedConfigName: "c", selectedInstance: "x", servicesConfigsController: {} }), "Cancel"],
  ["Config restart", ConfigRestartModal, () => ({ showConfigRestartConfirmModal: true, selectedConfigName: "c", selectedInstance: "x", instanceActions: none() }), "Not Now"],
  ["Delete user", DeleteUserModal, () => ({ showDeleteUserConfirmModal: true, selectedInstance: "x", usersState: { selectedUser: user, ...none() } }), "Cancel"],
  ["Duplicate", DuplicateInstanceModal, () => ({ showDuplicateModal: true, duplicateName: "", selectedInstance: "x", instanceActions: none() }), "Cancel"],
  ["Networks restart", NetworksRestartModal, () => ({ showNetworksRestartModal: true, selectedInstance: "x", instanceActions: none() }), "Not Now"],
  ["Privileges restart", PrivilegesRestartModal, () => ({ showPrivilegesRestartModal: true, selectedInstance: "x", instanceActions: none() }), "Not Now"],
  ["Remove instance", RemoveInstanceModal, () => ({ showRemoveInstanceConfirmModal: true, selectedInstance: "x", instanceActions: none(), destructiveConfirmText: "", destructiveDryRun: false, removeForce: false }), "Cancel"],
  ["Reset instance", ResetConfirmModal, () => ({ showResetConfirmModal: true, selectedInstance: "x", instanceActions: none(), destructiveConfirmText: "", destructiveDryRun: false }), "Cancel"],
  ["Reset two-factor", ResetTwoFactorModal, () => ({ showResetTwoFactorModal: true, selectedInstance: "x", usersState: { selectedUser: user, ...none() } }), "Cancel"],
  ["Restore backup", RestoreBackupModal, () => ({ showRestoreBackupModal: true, instanceActions: none(), loading: false }), "Cancel"],
  ["Rollback wizard", RestoreWizardModal, () => ({ showRollbackModal: true, restoreStep: 1, selectedInstance: "x", instanceActions: none(), loading: false, rollbackSnapshots: [], restoreArchiveId: "" }), "Cancel"],
  ["Command log", CommandLogModal, () => ({ showTerminalLogs: true, showNewInstanceModal: false, loading: false, terminalOutput: ["ok"], operationProgress: null }), "Close"]
];

describe("small modals", () => {
  for (const [name, Modal, props, other] of cases) {
    it(`${name}: the × of the card closes it, and so does ${other}`, async () => {
      const first = props();
      const { unmount } = render(Modal, first);
      await fireEvent.click(screen.getByRole("button", { name: "Close dialog" }));
      expect(screen.queryByRole("dialog")).toBeNull();
      unmount();

      const second = props();
      render(Modal, second);
      expect(screen.getByRole("dialog")).toBeInTheDocument();
      await fireEvent.click(screen.getByRole("button", { name: other, exact: true }));
      expect(screen.queryByRole("dialog")).toBeNull();
      // closing starts nothing
      for (const fn of Object.values(second.instanceActions || second.usersState || {})) {
        if (vi.isMockFunction(fn)) expect(fn).not.toHaveBeenCalled();
      }
    });
  }

  it("Reset two-factor sign-in closes the card and resets that user's second factor", async () => {
    const usersState = { selectedUser: user, resetTwoFactor: vi.fn() };
    render(ResetTwoFactorModal, { showResetTwoFactorModal: true, selectedInstance: "x", usersState });
    await fireEvent.click(screen.getByRole("button", { name: "Reset two-factor sign-in" }));
    expect(usersState.resetTwoFactor).toHaveBeenCalledWith("x");
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("the new-instance form: × and Cancel ask the parent to close it", async () => {
    const onclose = vi.fn();
    render(NewInstanceModal, { props: { show: true, progress: null }, events: { close: onclose } });
    await fireEvent.click(screen.getByRole("button", { name: "Close dialog" }));
    await fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onclose).toHaveBeenCalledTimes(2);
  });

  it("the new-instance log: Close asks the parent to close it once the run is over", async () => {
    const onclose = vi.fn();
    render(NewInstanceModal, { props: { show: true, showTerminalLogs: true, loading: false, terminalOutput: ["done"], progress: null }, events: { close: onclose } });
    await fireEvent.click(screen.getByRole("button", { name: "Close", exact: true }));
    expect(onclose).toHaveBeenCalledTimes(1);
  });

  it("the other-containers question: × cancels it without confirming", async () => {
    const onCancel = vi.fn();
    const onConfirm = vi.fn();
    render(ProxyOtherContainersModal, { pending: { action: "stop", names: ["web"] }, onConfirm, onCancel });
    await fireEvent.click(screen.getByRole("button", { name: "Close dialog" }));
    expect(onCancel).toHaveBeenCalledTimes(1);
    expect(onConfirm).not.toHaveBeenCalled();
  });
});
