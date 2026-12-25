<!--
  The settings of the ELN's .env as a form: groups that open and close, one
  control per setting by its kind, one Save for all of it. What the form says
  about a setting (title, explanation, kind, choices) comes from the server.
-->
<script>
  import { untrack } from "svelte";
  import { selectedInstanceStatus } from "../state/app-state.js";
  import DataState from "./DataState.svelte";
  import { createEnvSettings, choiceOptions, settingNames } from "../state/env-settings.svelte.js";

  // onsaved gets {changed, wasRunning} after a save; onnames the names of the
  // variables the form sets (null while it has none).
  let { instance = "", onsaved = () => {}, onnames = () => {} } = $props();

  const env = createEnvSettings();

  $effect(() => {
    const name = instance;
    untrack(() => env.load(name));
  });
  $effect(() => {
    onnames(env.settings ? new Set(settingNames(env.settings)) : null);
  });

  const hasProblem = (group) => group.settings.some((s) => s.problem);
  const inputId = (s) => `env-${s.name}`;

  async function submit(event) {
    event.preventDefault();
    const res = await env.save(instance);
    if (res) onsaved(res);
  }

  const off = $derived($selectedInstanceStatus !== "Up");
</script>

<DataState
  loading={!env.settings}
  error={env.settings ? "" : env.loadError}
  empty={!env.settings}
  failedText="The settings could not be read."
  onRetry={() => env.load(instance)}
>
  {#if env.settings}
    <form class="env-settings" onsubmit={submit} aria-label="Settings of the ELN">
      {#if env.settings.warnings.length > 0}
        <div class="alert alert-warning" role="alert" style="margin-bottom: 12px; padding: 10px 14px;">
          <div class="alert-content">
            <ul style="margin: 0; padding-left: 18px;">
              {#each env.settings.warnings as w (w.name + w.text)}
                <li>{w.text}</li>
              {/each}
            </ul>
          </div>
        </div>
      {/if}

      {#each env.settings.groups as group, i (group.name)}
        <details open={i === 0 || hasProblem(group)} style="margin-bottom: 8px;">
          <summary><strong>{group.title}</strong></summary>
          <div style="padding: 6px 0 6px 18px;">
            <p style="color: var(--text-muted); font-size: 12px; margin: 0 0 10px;">{group.help}</p>

            {#each group.settings as s (s.name)}
              <div class="env-setting" style="margin-bottom: 14px;">
                {#if s.kind === "switch"}
                  <div class="setting-row">
                    <label for={inputId(s)}>{s.title}</label>
                    <label class="switch">
                      <input
                        id={inputId(s)}
                        type="checkbox"
                        aria-describedby={`${inputId(s)}-help`}
                        checked={env.draft[s.name]}
                        onchange={(e) => env.setValue(s.name, e.target.checked)}
                      />
                      <span class="slider"></span>
                    </label>
                  </div>
                {:else}
                  <label for={inputId(s)} style="display: block; font-size: 13px; margin-bottom: 4px;">{s.title}</label>
                  {#if s.kind === "choice"}
                    <select
                      id={inputId(s)}
                      aria-describedby={`${inputId(s)}-help`}
                      value={env.draft[s.name]}
                      onchange={(e) => env.setValue(s.name, e.target.value)}
                    >
                      {#each choiceOptions(s) as o (o.value)}
                        <option value={o.value}>{o.label}</option>
                      {/each}
                    </select>
                  {:else if s.kind === "number"}
                    <span style="display: inline-flex; gap: 8px; align-items: center;">
                      <input
                        id={inputId(s)}
                        type="number"
                        min={s.min}
                        max={s.max}
                        step="1"
                        placeholder={s.default}
                        aria-describedby={`${inputId(s)}-help`}
                        value={env.draft[s.name]}
                        oninput={(e) => env.setValue(s.name, e.target.value)}
                      />
                      {#if s.unit}<span style="font-size: 12px; color: var(--text-muted);">{s.unit}</span>{/if}
                    </span>
                  {:else if s.kind === "secret"}
                    <span style="display: inline-flex; gap: 8px; align-items: center;">
                      <input
                        id={inputId(s)}
                        type="password"
                        autocomplete="new-password"
                        placeholder={env.removed[s.name] ? "Will be removed when you save" : s.hasValue ? "Saved; leave empty to keep it" : ""}
                        aria-describedby={`${inputId(s)}-help`}
                        disabled={env.removed[s.name]}
                        value={env.draft[s.name]}
                        oninput={(e) => env.setValue(s.name, e.target.value)}
                      />
                      {#if env.removed[s.name]}
                        <button type="button" class="btn btn-sm btn-neutral" onclick={() => env.remove(s.name, false)}>Keep it</button>
                      {:else if s.hasValue}
                        <button type="button" class="btn btn-sm btn-delete" aria-label={`Remove ${s.title}`} onclick={() => env.remove(s.name, true)}>Remove</button>
                      {/if}
                    </span>
                  {:else}
                    <input
                      id={inputId(s)}
                      type="text"
                      placeholder={s.example}
                      aria-describedby={`${inputId(s)}-help`}
                      value={env.draft[s.name]}
                      oninput={(e) => env.setValue(s.name, e.target.value)}
                    />
                  {/if}
                {/if}
                <div id={`${inputId(s)}-help`} style="color: var(--text-muted); font-size: 12px; margin-top: 3px;">{s.help}</div>
                {#if s.problem}
                  <div class="env-problem" style="color: var(--color-danger); font-size: 12px; margin-top: 3px;">The value now in the file {s.problem}.</div>
                {/if}
                <small style="font-size: 11px; color: var(--text-muted);"><code>{s.name}</code></small>
              </div>
            {/each}

            {#if group.testMail}
              <div class="env-test-mail" style="border-top: 1px solid var(--border-color, #ddd); padding-top: 10px;">
                <strong style="font-size: 13px;">Send a test e-mail</strong>
                <p style="color: var(--text-muted); font-size: 12px; margin: 2px 0 6px;">
                  Uses the values above, also those you have not saved yet. Nothing is saved by it.
                </p>
                {#if off}
                  <p style="font-size: 12px; margin: 0 0 6px;">The instance is off. The ELN itself sends the e-mail, so turn it on first.</p>
                {/if}
                <div style="display: flex; gap: 8px; align-items: center;">
                  <label for="env-test-mail-to" style="font-size: 13px;">Send it to</label>
                  <input
                    id="env-test-mail-to"
                    type="text"
                    inputmode="email"
                    placeholder="you@example.org"
                    style="flex: 1;"
                    bind:value={env.testTo}
                    onkeydown={(e) => {
                      if (e.key === "Enter") {
                        e.preventDefault();
                        if (!off && env.testTo.trim()) env.sendTestMail(instance);
                      }
                    }}
                  />
                  <button
                    type="button"
                    class="btn btn-sm btn-start"
                    disabled={off || env.testing || !env.testTo.trim()}
                    onclick={() => env.sendTestMail(instance)}
                  >
                    {env.testing ? "Sending..." : "Send"}
                  </button>
                </div>
                {#if env.testResult}
                  <div
                    class={`alert ${env.testResult.ok ? "alert-success" : "alert-danger"}`}
                    role={env.testResult.ok ? "status" : "alert"}
                    style="margin-top: 8px; padding: 8px 12px;"
                  >
                    <div class="alert-content">{env.testResult.text}</div>
                  </div>
                {/if}
              </div>
            {/if}
          </div>
        </details>
      {/each}

      {#if env.settings.managed.length > 0}
        <div style="color: var(--text-muted); font-size: 12px; margin: 8px 0;">
          Set by chemOrc, not here:
          {#each env.settings.managed as m, i (m.name)}
            <span title={m.text}><code>{m.name}</code>{i < env.settings.managed.length - 1 ? ", " : "."}</span>
          {/each}
        </div>
      {/if}

      {#if env.saveError}
        <div class="alert alert-danger" role="alert" style="margin: 8px 0; padding: 8px 12px;">
          <div class="alert-content">{env.saveError}</div>
        </div>
      {/if}
      <div style="display: flex; gap: 12px; align-items: center; margin: 8px 0 4px;">
        <button type="submit" class="btn btn-save" disabled={!env.changed || env.saving}>Save</button>
        {#if env.saved}<span role="status" style="font-size: 13px; color: var(--text-muted);">Saved.</span>{/if}
      </div>
    </form>
  {/if}
</DataState>
