<script lang="ts">
  import { onMount } from "svelte";
  import { ConfigService } from "@bindings/desktop";
  import { store } from "$lib/store.svelte";
  import PresetInput from "$lib/components/PresetInput.svelte";
  import AgentModelFields from "$lib/components/AgentModelFields.svelte";
  import Select from "$lib/components/Select.svelte";
  import { POLL_INTERVALS } from "$lib/settingPresets";
  import { appearance, FLAVORS, THEME_IDS, DEFAULT_THEME_ID, type ThemeId } from "$lib/theme-runtime.svelte";
  import Button from "$lib/components/Button.svelte";
  import SetupChecklist from "$lib/components/SetupChecklist.svelte";
  import Disclosure from "$lib/components/Disclosure.svelte";
  import Icon from "$lib/components/Icon.svelte";
  import { agentName } from "$lib/ssh";

  // First-run setup connects Linear and saves workspace defaults. Repositories
  // are added from the empty workspace after setup, just as in the TUI.
  let key = $state("");
  let keyField: HTMLInputElement;
  let keyState = $state<"idle" | "checking" | "ok" | "bad">("idle");
  let keyMsg = $state("");
  let agent = $state("claude");
  let theme = $state<ThemeId>(DEFAULT_THEME_ID);
  let themeIds = $state<ThemeId[]>(THEME_IDS);
  let concurrencyCap = $state<number | null | undefined>(2);
  let globalCap = $state<number | null | undefined>(4);
  let pollInterval = $state("60s");
  let submitting = $state(false);
  let error = $state("");

  const invalidLimit = (value: number | null | undefined) => value != null && (!Number.isInteger(value) || value < 1);
  const limitsInvalid = $derived(invalidLimit(concurrencyCap) || invalidLimit(globalCap));
  // A check in flight does not disable "Start Lola": the blur that starts it
  // lands just before the click, and submit waits for that same check.
  const canSubmit = $derived(key.trim() !== "" && !limitsInvalid && !submitting);
  // The checklist's key row follows this screen's own check: no config exists
  // yet, so the doctor has no key to look at.
  const keyItem = $derived(keyState === "ok" ? "ok" : keyState === "bad" ? "todo" : "unknown");

  // Linear's page for personal API keys. Opened by the system browser, never
  // window.open: through the daemon when one runs, else through the app,
  // which opens only this one fixed page (no daemon runs before setup).
  const LINEAR_KEY_URL = "https://linear.app/settings/account/security";
  let helpErr = $state("");
  async function openKeyHelp() {
    helpErr = "";
    if (store.alive) return void (await store.openURL(LINEAR_KEY_URL));
    try {
      await ConfigService.OpenLinearKeyHelp();
    } catch {
      helpErr = `Open ${LINEAR_KEY_URL} in your browser.`;
    }
  }

  onMount(() => {
    let active = true;
    keyField.focus();
    void ConfigService.Themes().then((allowed) => {
      const known = THEME_IDS.filter((id) => (allowed ?? []).includes(id));
      if (active && known.length) themeIds = known;
    }).catch(() => { /* Retain the local themes if the catalog is unavailable. */ });
    return () => { active = false; };
  });

  // Run on blur as well as on the button, so the verdict is on screen before
  // "Start Lola" is pressed. One check at a time; a later caller (submit)
  // waits for the one in flight instead of asking Linear twice.
  let pending: Promise<void> | null = null;
  function validateKey(): Promise<void> {
    if (!key.trim()) return Promise.resolve();
    if (pending) return pending;
    const checkedKey = key;
    keyState = "checking";
    keyMsg = "";
    pending = (async () => {
      try {
        await ConfigService.ValidateLinearKey(checkedKey.trim());
        if (key !== checkedKey) return;
        keyState = "ok";
        keyMsg = "Key is valid.";
      } catch (e) {
        if (key !== checkedKey) return;
        keyState = "bad";
        keyMsg = String(e);
      }
    })().finally(() => { pending = null; });
    return pending;
  }

  async function submit() {
    if (!canSubmit) return;
    const values = {
      linearKey: key.trim(), agent, theme,
      concurrencyCap: concurrencyCap ?? 2,
      globalCap: globalCap ?? 4,
      pollInterval: pollInterval.trim() || "60s",
    };
    submitting = true;
    error = "";
    try {
      // Validate automatically so completing setup needs no separate click.
      // A failure is said next to the key, where the fix is typed. Nothing is
      // saved and no daemon starts until Linear accepted this exact key.
      if (pending) await pending;
      if (keyState !== "ok" || key.trim() !== values.linearKey) {
        keyState = "idle";
        await validateKey();
      }
      if (keyState !== "ok") return;
      const res = await ConfigService.Setup(values);
      key = "";
      store.hasConfig = true;
      // Configuration is saved. A cosmetic bridge read must not hold the
      // first-run screen open or delay starting the daemon.
      void appearance.init().catch(() => {});
      store.setFlash(res.message || "Setup complete. Add a project when you’re ready.", res.keychainStored ? "good" : "warn");
      await store.startDaemon();
    } catch (e) {
      error = String(e);
    } finally {
      submitting = false;
    }
  }
</script>

{#snippet step(n: number)}
  <span class="grid size-6 place-items-center rounded-full bg-sel num text-sm text-ink-2" aria-hidden="true">{n}</span>
{/snippet}

<div class="grid h-full overflow-y-auto p-4 sm:p-6">
  <div class="m-auto w-full max-w-lg py-4">
    <h1 class="text-xl text-ink">Welcome to Lola</h1>
    <p class="mt-1 mb-8 text-ink-2">Lola watches Linear and starts a coding agent for each issue you choose. </p>

    <form onsubmit={(event) => { event.preventDefault(); void submit(); }}>
      <fieldset disabled={submitting} class="grid min-w-0 gap-8">
        <div class="grid min-w-0 grid-cols-[1.5rem_minmax(0,1fr)] gap-x-3">
          {@render step(1)}
          <div class="min-w-0">
            <h2 class="text-lg text-ink">Connect Linear</h2>
            <label for="setup-linear-key" class="mt-3 mb-1.5 block text-ink">Linear API key</label>
            <div class="flex gap-2">
              <input
                id="setup-linear-key"
                type="password"
                autocomplete="off"
                required
                bind:this={keyField}
                class="min-w-0 flex-1 rounded border border-edge bg-canvas px-2 py-1.5 font-mono text-ink placeholder:text-placeholder"
                placeholder="lin_api_…"
                bind:value={key}
                oninput={() => { keyState = "idle"; keyMsg = ""; }}
                onblur={() => { if (keyState === "idle") void validateKey(); }}
              />
              <Button variant="secondary" size="md" disabled={!key.trim() || keyState === "checking"} onclick={validateKey}>
                {keyState === "checking" ? "Checking…" : "Validate"}
              </Button>
            </div>
            {#if keyState === "ok"}<p class="mt-1.5 flex items-center gap-1.5 text-sm text-ink" role="status"><Icon name="check" size={14} class="text-good" />{keyMsg}</p>{/if}
            {#if keyState === "bad"}<p class="mt-1.5 text-sm text-bad" role="alert">{keyMsg}</p>{/if}
            <div class="mt-1.5 flex flex-wrap items-center justify-between gap-x-3 text-sm text-faint">
              <span>Stored in the macOS Keychain when you start.</span>
              <Button size="xs" class="-mr-2 text-info!" onclick={openKeyHelp}>Where do I get a Linear key?</Button>
            </div>
            {#if helpErr}<p class="mt-1 text-sm text-warn">{helpErr}</p>{/if}
          </div>
        </div>

        <!-- What else stands between install and a first agent on a real issue,
             re-checked whenever the window comes back from a terminal. -->
        <div class="grid min-w-0 grid-cols-[1.5rem_minmax(0,1fr)] gap-x-3">
          {@render step(2)}
          <SetupChecklist setup linearKey={keyItem} />
        </div>

        <div class="grid gap-4 border-t border-edge pt-4">
          <Disclosure label="Defaults" hint={`${agentName(agent)}, ${concurrencyCap ?? 2} per project, ${globalCap ?? 4} in total`} class="-ml-2.5">
            <div class="grid min-w-0 gap-4 pt-3 pl-2.5 sm:grid-cols-2">
              <AgentModelFields provider={agent} providerLabel="Default agent" labelClass="text-ink" onProviderChange={(value) => { agent = value; }} />
              <label class="grid min-w-0 gap-1.5">
                <span class="text-ink">Theme</span>
                <Select aria-label="Theme" bind:value={theme}>
                  {#each themeIds as id}<option value={id}>{FLAVORS[id].label}</option>{/each}
                </Select>
              </label>
              <label class="grid min-w-0 gap-1.5">
                <span class="text-ink">Agents per project</span>
                <input type="number" min="1" step="1" placeholder="2" aria-invalid={invalidLimit(concurrencyCap)}
                  class="w-full rounded border border-edge bg-canvas num px-2 py-1.5 text-ink" bind:value={concurrencyCap} />
              </label>
              <label class="grid min-w-0 gap-1.5">
                <span class="text-ink">Total running agents</span>
                <input type="number" min="1" step="1" placeholder="4" aria-invalid={invalidLimit(globalCap)}
                  class="w-full rounded border border-edge bg-canvas num px-2 py-1.5 text-ink" bind:value={globalCap} />
              </label>
              <div class="grid min-w-0 gap-1.5 sm:col-span-2">
                <span class="text-ink">Poll interval</span>
                <PresetInput label="Poll interval" value={pollInterval} options={POLL_INTERVALS} disabled={submitting} onChange={(value) => { pollInterval = value; }} />
              </div>
              <p class="text-sm text-faint sm:col-span-2">You can change these later in Settings.</p>
            </div>
          </Disclosure>
          {#if limitsInvalid}<p class="text-sm text-bad" role="alert">Agent limits must be whole numbers of at least 1.</p>{/if}
          {#if error}<p class="text-sm text-bad" role="alert">{error}</p>{/if}

          <div class="flex items-center justify-end gap-3">
            {#if !key.trim()}<span class="text-sm text-faint">Paste a Linear key to start.</span>{/if}
            <Button type="submit" variant="primary" size="md" class="px-4" disabled={!canSubmit} loading={submitting}>
              {submitting ? "Starting…" : "Start Lola"}
            </Button>
          </div>
        </div>
      </fieldset>
    </form>
  </div>
</div>
