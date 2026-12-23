// The command log: the output of the command that streams it, and whether the
// command failed. The outcome is kept apart from the page's error message,
// which the user can dismiss (the log would then read "completed
// successfully" for a failed command).
export function createCommandLog({ dialogs, notify }) {
  let output = $state([]);
  let failed = $state(false);

  return {
    get output() {
      return output;
    },
    get failed() {
      return failed;
    },
    // what the actions that stream into the log report through
    notify: {
      ...notify,
      setError(message) {
        notify.setError(message);
        if (message && dialogs.open.commandLog) failed = true;
      }
    },
    // what instance-actions.js reads and writes of it
    bindings: {
      getTerminalOutput: () => output,
      setTerminalOutput: (lines) => (output = lines),
      setShowTerminalLogs(show) {
        if (show) failed = false; // a new command
        dialogs.open.commandLog = show;
      }
    },
    // reset: the session ended
    reset() {
      output = [];
    }
  };
}
