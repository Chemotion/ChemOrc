<script>
  // Every dialog of the page. Which ones are open, and which one Escape closes,
  // is in lib/state/dialogs.svelte.js; what is typed into those that act on an
  // instance in instance-forms.svelte.js.
  import ConfigEditorModal from "./modals/ConfigEditorModal.svelte";
  import WelcomeMessageModal from "./modals/WelcomeMessageModal.svelte";
  import PatchModal from "./modals/PatchModal.svelte";
  import WorkspaceFileModal from "./modals/WorkspaceFileModal.svelte";
  import NewInstanceModal from "./modals/NewInstanceModal.svelte";
  import NewUserModal from "./modals/NewUserModal.svelte";
  import RecoverSiteModal from "./modals/RecoverSiteModal.svelte";
  import CommandLogModal from "./modals/CommandLogModal.svelte";
  import ResetConfirmModal from "./modals/ResetConfirmModal.svelte";
  import RemoveInstanceModal from "./modals/RemoveInstanceModal.svelte";
  import ResetTwoFactorModal from "./modals/ResetTwoFactorModal.svelte";
  import DeleteUserModal from "./modals/DeleteUserModal.svelte";
  import ConfigDeleteModal from "./modals/ConfigDeleteModal.svelte";
  import ConfigRestartModal from "./modals/ConfigRestartModal.svelte";
  import PrivilegesRestartModal from "./modals/PrivilegesRestartModal.svelte";
  import AddressRestartModal from "./modals/AddressRestartModal.svelte";
  import NetworksRestartModal from "./modals/NetworksRestartModal.svelte";
  import DuplicateInstanceModal from "./modals/DuplicateInstanceModal.svelte";
  import RestoreWizardModal from "./modals/RestoreWizardModal.svelte";
  import UpgradeInstanceModal from "./modals/UpgradeInstanceModal.svelte";
  import RestoreBackupModal from "./modals/RestoreBackupModal.svelte";

  let {
    dialogs,
    feedback,
    commandLog,
    commandLogHidden, // the Logs page is read while the command runs
    operationProgress,
    forms,
    selected, // the selected instance, and what is read of it:
    areas,
    instanceActions,
    users,
    workspace,
    recoverSite,
    host,
    proxyType, // the configured reverse proxy, "" when there is none
    onCreateInstance
  } = $props();
</script>

<!-- New Instance Modal -->
<NewInstanceModal
  show={dialogs.open.newInstance}
  loading={feedback.loading}
  localAddress={host.info?.localAddress || ""}
  defaultAdmin={host.info?.defaultAdmin || { email: "" }}
  {proxyType}
  onclose={() => {
    dialogs.open.newInstance = false;
  }}
  oncreate={onCreateInstance}
/>

<CommandLogModal
  errorMessage={feedback.error}
  loading={feedback.loading}
  {operationProgress}
  showNewInstanceModal={dialogs.open.newInstance}
  hidden={commandLogHidden}
  bind:showTerminalLogs={dialogs.open.commandLog}
  terminalCommandFailed={commandLog.failed}
  terminalOutput={commandLog.output}
/>

<!-- New User Modal -->
<NewUserModal
  show={dialogs.open.newUser}
  loading={feedback.loading}
  onclose={() => (dialogs.open.newUser = false)}
  oncreate={async (user) => {
    // refused, the dialog stays with what was typed
    if (await users.createUser(selected.name, user)) dialogs.open.newUser = false;
  }}
/>

<ResetConfirmModal
  bind:destructiveConfirmText={forms.destructive.confirmText}
  bind:destructiveDryRun={forms.destructive.dryRun}
  {instanceActions}
  selectedInstance={selected.name}
  bind:showResetConfirmModal={dialogs.open.resetInstance}
/>

<RemoveInstanceModal
  bind:destructiveConfirmText={forms.destructive.confirmText}
  bind:destructiveDryRun={forms.destructive.dryRun}
  {instanceActions}
  bind:removeForce={forms.destructive.force}
  selectedInstance={selected.name}
  bind:showRemoveInstanceConfirmModal={dialogs.open.removeInstance}
/>

<ResetTwoFactorModal
  selectedInstance={selected.name}
  bind:showResetTwoFactorModal={dialogs.open.resetTwoFactor}
  usersState={users}
/>

<DeleteUserModal
  selectedInstance={selected.name}
  bind:showDeleteUserConfirmModal={dialogs.open.deleteUser}
  usersState={users}
/>


<!-- Configuration Editor Modal -->
<ConfigEditorModal
  show={dialogs.open.configEditor}
  selectedInstance={selected.name}
  selectedConfigName={areas.file.name}
  configs={areas.configs}
  loading={feedback.loading}
  structuredConfigData={areas.file.data}
  structuredImageKeys={areas.file.imageKeys}
  structuredImageSections={areas.file.imageSections}
  structuredSections={areas.file.sections}
  fetchState={areas.file.fetch}
  onretry={areas.readFileAgain}
  onclose={areas.closeFile}
  onSaveStructuredKey={(key) => areas.saveKey(key)}
  onEnvSaved={(saved) => areas.envSaved(saved)}
  onDeleteStructuredKey={(key) => areas.deleteKey(key)}
/>

<WelcomeMessageModal
  show={dialogs.open.welcomeMessage}
  instanceName={selected.name}
  file={areas.welcomeFile}
  onclose={() => (dialogs.open.welcomeMessage = false)}
  onhold={(held) => (dialogs.held.welcomeMessage = held)}
  onfailed={() => areas.read.configs(selected.name)}
  onsaved={(message) => {
    feedback.notify.setSuccess(message);
    areas.read.configs(selected.name);
  }}
/>

<!-- Patches (the image's chemotion patch command) -->
<PatchModal
  show={dialogs.open.patch}
  instanceName={selected.name}
  onclose={() => (dialogs.open.patch = false)}
  onchanged={() => selected.fetchStatus(selected.name)}
/>

<ConfigDeleteModal
  selectedConfigName={areas.file.name}
  selectedInstance={selected.name}
  servicesConfigsController={areas.servicesConfigs}
  bind:showConfigDeleteConfirmModal={dialogs.open.configDelete}
  bind:showConfigRestartConfirmModal={dialogs.open.configRestart}
/>

<ConfigRestartModal
  {instanceActions}
  selectedConfigName={areas.file.name}
  selectedInstance={selected.name}
  bind:showConfigEditorModal={dialogs.open.configEditor}
  bind:showConfigRestartConfirmModal={dialogs.open.configRestart}
/>

<PrivilegesRestartModal
  {instanceActions}
  selectedInstance={selected.name}
  bind:showPrivilegesRestartModal={dialogs.open.privilegesRestart}
/>

<AddressRestartModal
  {instanceActions}
  selectedInstance={selected.name}
  bind:showAddressRestartModal={dialogs.open.addressRestart}
/>

<NetworksRestartModal
  {instanceActions}
  selectedInstance={selected.name}
  bind:showNetworksRestartModal={dialogs.open.networksRestart}
/>

<!-- Workspace File Editor Modal -->
<WorkspaceFileModal {workspace} loading={feedback.loading} />

<DuplicateInstanceModal
  bind:duplicateName={forms.duplicateName}
  {instanceActions}
  loading={feedback.loading}
  selectedInstance={selected.name}
  bind:showDuplicateModal={dialogs.open.duplicate}
/>

<RestoreWizardModal
  {instanceActions}
  loading={feedback.loading}
  restoreArchiveId={forms.wizard.archiveId}
  restoreRemote={forms.wizard.remote}
  bind:restoreMoveBackups={forms.wizard.moveBackups}
  bind:restoreMoveSchedules={forms.wizard.moveSchedules}
  bind:restoreNameWarned={forms.wizard.nameWarned}
  bind:restoreRemoveRetired={forms.wizard.removeRetired}
  restoreResult={forms.wizard.result}
  bind:restoreStep={forms.wizard.step}
  bind:restoreTakeName={forms.wizard.takeName}
  bind:rollbackName={forms.wizard.newName}
  bind:rollbackSnapshot={forms.snapshots.chosen}
  rollbackSnapshots={forms.snapshots.list}
  rollbackSnapshotsError={forms.snapshots.error}
  selectedInstance={selected.name}
  bind:showRollbackModal={dialogs.open.restoreWizard}
/>

<UpgradeInstanceModal
  {instanceActions}
  loading={feedback.loading}
  selectedInstance={selected.name}
  bind:showUpgradeModal={dialogs.open.upgrade}
  bind:upgradeAction={forms.upgrade.action}
  bind:upgradeStartAfter={forms.upgrade.startAfter}
  bind:upgradeTakeSnapshot={forms.upgrade.takeSnapshot}
  bind:upgradeUse={forms.upgrade.use}
/>

<RecoverSiteModal recover={recoverSite} />

<RestoreBackupModal
  {instanceActions}
  loading={feedback.loading}
  bind:restoreAccessAddress={forms.restoreBackup.accessAddress}
  bind:restoreDBFile={forms.restoreBackup.dbFile}
  bind:restoreDataFile={forms.restoreBackup.dataFile}
  bind:restoreExternalFile={forms.restoreBackup.folderFile}
  bind:restoreGivenName={forms.restoreBackup.givenName}
  bind:restorePort={forms.restoreBackup.port}
  bind:showRestoreBackupModal={dialogs.open.restoreBackup}
/>
