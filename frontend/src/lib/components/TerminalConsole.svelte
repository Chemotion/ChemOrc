<script>
  import { onMount, onDestroy, tick } from "svelte";
  import { Terminal } from "xterm";
  import { FitAddon } from "xterm-addon-fit";
  import "xterm/css/xterm.css";

  export let selectedInstance = "";
  export let activeConsoleType = "shell"; // 'shell', 'railsc', 'psql'
  export let apiToken = "";
  export let BACKEND_URL = "";
  // A hidden console keeps running (the Console page hides its consoles
  // while another page is shown); it is fitted again once shown.
  export let visible = true;

  // The server's close reason when the console's process ended (the user
  // typed `exit`): a fresh console takes its place. Not when it ended within
  // RESTART_MIN_MS, so a console that can't start doesn't restart forever.
  const CONSOLE_ENDED = "console ended";
  const RESTART_MIN_MS = 2000;

  let terminalElement;
  let termSocket;
  let termInstance;
  let fitAddon;

  // The console connects for one instance and type. Changing either (the
  // Console page's Shell/Rails/PostgreSQL buttons) must reconnect: before,
  // the component connected only on mount and kept the old console.
  let mounted = false;
  let connectedKey = null;
  $: consoleKey = `${selectedInstance}\n${activeConsoleType}`;
  $: if (mounted && consoleKey !== connectedKey) initTerminal();

  $: if (visible && termInstance) tick().then(() => {
    handleResize();
    termInstance?.focus?.();
  });

  function handleResize() {
    if (visible && termInstance && fitAddon) {
      fitAddon.fit();
      if (termSocket && termSocket.readyState === WebSocket.OPEN) {
        termSocket.send(`resize:${termInstance.cols},${termInstance.rows}`);
      }
    }
  }

  function initTerminal() {
    if (!terminalElement) return;
    connectedKey = consoleKey;

    closeTerminal();

    const term = (termInstance = new Terminal({
      cursorBlink: true,
      theme: {
        background: "#1a202c",
        foreground: "#a0aec0",
      }
    }));

    fitAddon = new FitAddon();
    termInstance.loadAddon(fitAddon);
    termInstance.open(terminalElement);
    if (visible) fitAddon.fit(); // a hidden element has no size to fit

    const loc = window.location;
    let wsUri = loc.protocol === "https:" ? "wss:" : "ws:";
    if (BACKEND_URL) {
      const backendHost = BACKEND_URL.replace(/^https?:\/\//, "");
      wsUri += "//" + backendHost;
    } else {
      wsUri += "//" + loc.host;
    }
    wsUri += `/api/instances/${encodeURIComponent(selectedInstance)}/console/ws?type=${encodeURIComponent(activeConsoleType)}`;
    if (apiToken) {
      wsUri += `&token=${encodeURIComponent(apiToken)}`;
    }

    // handlers use this connection's own terminal and socket: after a
    // reconnect the old socket's close event must not write into the new one
    const socket = (termSocket = new WebSocket(wsUri));
    socket.binaryType = "arraybuffer";
    let openedAt = 0;

    socket.onopen = () => {
      openedAt = Date.now();
      term.write("\r\n*** Connected to Instance Console ***\r\n");
      socket.send(`resize:${term.cols},${term.rows}`);
    };

    socket.onmessage = (event) => {
      if (event.data instanceof ArrayBuffer) {
        term.write(new Uint8Array(event.data));
      } else {
        term.write(event.data);
      }
    };

    socket.onclose = (event) => {
      if (socket !== termSocket) return;
      if (event?.code === 1000 && event.reason === CONSOLE_ENDED && openedAt && Date.now() - openedAt >= RESTART_MIN_MS) {
        initTerminal(); // a fresh console in place of the one that was exited
      } else if (event?.code === 1001) {
        term.write("\r\n*** chemOrc stopped: console closed ***\r\n");
      } else {
        term.write("\r\n*** Connection Closed ***\r\n");
      }
    };

    socket.onerror = () => {
      if (socket === termSocket) term.write("\r\n*** Connection Error ***\r\n");
    };

    term.onData((data) => {
      if (socket.readyState === WebSocket.OPEN) {
        socket.send(data);
      }
    });

    window.addEventListener("resize", handleResize);
  }

  function closeTerminal() {
    window.removeEventListener("resize", handleResize);
    const socket = termSocket;
    termSocket = null;
    if (socket) {
      socket.close();
    }
    if (termInstance) {
      termInstance.dispose();
      termInstance = null;
    }
  }

  onMount(() => {
    mounted = true; // the reactive statement above connects
  });

  onDestroy(() => {
    closeTerminal();
  });
</script>

<div bind:this={terminalElement} class="terminal-container" style:display={visible ? null : "none"} style="height: 100%; min-height: 450px; background-color: #1a202c; border-radius: 6px; padding: 12px;"></div>

<style>
  .terminal-container {
    width: 100%;
    box-sizing: border-box;
  }
</style>
