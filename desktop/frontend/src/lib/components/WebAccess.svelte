<script lang="ts">
  import { onMount } from "svelte";
  import { ConfigService } from "@bindings/desktop";
  import type { WebAccessDTO } from "@bindings/desktop/models";
  import Button from "./Button.svelte";
  import CommandCopy from "./CommandCopy.svelte";
  import Select from "./Select.svelte";
  import SettingsGroup from "./SettingsGroup.svelte";

  let current = $state<WebAccessDTO>();
  let address = $state("");
  let port = $state(0);
  let username = $state("");
  let password = $state("");
  let confirmation = $state("");
  let editing = $state(false);
  let busy = $state(false);
  let error = $state("");
  const input = "w-full rounded border border-edge bg-canvas px-2 py-1.5 outline-none focus:border-accent";

  function reset(info: WebAccessDTO) {
    address = info.bind;
    port = info.port;
    username = info.username;
    password = confirmation = "";
    editing = !info.enabled || !!info.problem;
  }

  async function update(action?: "enable" | "disable") {
    if (busy) return;
    if (action === "enable" && password !== confirmation) {
      error = "The passwords don’t match.";
      return;
    }
    busy = true;
    error = "";
    try {
      if (action === "enable") await ConfigService.ConfigureWebAccess(address, port, username, password);
      if (action === "disable") await ConfigService.DisableWebAccess();
    } catch (e) {
      error = String(e);
    } finally {
      password = confirmation = "";
    }
    // A restart error can happen after the config was saved. Always re-read it.
    try {
      current = await ConfigService.WebAccess();
      reset(current);
    } catch (e) {
      error ||= String(e);
    } finally {
      busy = false;
    }
  }

  onMount(() => { void update(); });
</script>

<div class="max-w-[580px]">
  {#if error}<p role="alert" class="mb-4 text-bad">{error}</p>{/if}
  {#if current}
    {@const info = current}
    <SettingsGroup title={info.enabled ? "Web access enabled" : "Connect from a browser"}
      description="Anyone who signs in can use your projects and run terminal commands as you. Choose a trusted network.">
      {#if info.enabled}
        {#if info.problem}
          <p role="alert" class="text-bad">{info.problem}</p>
        {:else}
          <div class="grid min-w-0 gap-1">
            <CommandCopy command={info.url} />
            <p class="text-sm text-faint">Sign in as <span class="selectable text-ink">{info.username}</span> while the daemon is running.</p>
          </div>
          <div class="grid min-w-0 gap-1">
            <p class="text-sm">{info.customTLS ? "Certificate SHA-256" : "Check this SHA-256 fingerprint before trusting the self-signed certificate."}</p>
            <code class="selectable break-all font-mono text-sm text-ink-2">{info.fingerprint}</code>
          </div>
        {/if}
        <div class="flex items-center gap-2">
          {#if !editing}<Button variant="secondary" disabled={busy} onclick={() => editing = true}>Change login or address</Button>{/if}
          <Button variant="danger" disabled={busy} onclick={() => update("disable")}>Disable and sign everyone out</Button>
        </div>
      {/if}
      {#if editing}
        <form class="grid gap-4" onsubmit={e => { e.preventDefault(); void update("enable"); }}>
          <div class="grid grid-cols-[minmax(0,1fr)_6rem] gap-3">
            <div class="grid gap-1.5">
              <span>Listen on</span>
              <Select aria-label="Listen on" bind:value={address} disabled={busy}>
                {#each info.addresses ?? [] as ip (ip)}
                  <option value={ip}>{ip.startsWith("127.") || ip === "::1" ? "This computer only" : "LAN"} · {ip}</option>
                {/each}
              </Select>
            </div>
            <label class="grid gap-1.5">Port
              <input class={input} type="number" min="1" max="65535" required disabled={busy} bind:value={port} />
            </label>
          </div>
          <label class="grid gap-1.5">Username
            <input class={input} autocomplete="username" autocapitalize="none" spellcheck="false"
              required maxlength="128" disabled={busy} bind:value={username} />
          </label>
          <label class="grid gap-1.5">New password
            <input class={input} type="password" required autocomplete="new-password" placeholder="At least 15 characters"
              minlength="15" disabled={busy} bind:value={password} />
          </label>
          <label class="grid gap-1.5">Confirm password
            <input class={input} type="password" required autocomplete="new-password"
              minlength="15" disabled={busy} bind:value={confirmation} />
          </label>
          <div class="flex items-center gap-2">
            <Button type="submit" variant="primary" loading={busy}>
              {info.enabled ? "Apply and sign everyone out" : "Enable web access"}
            </Button>
            {#if info.enabled && !info.problem}
              <Button disabled={busy} onclick={() => reset(info)}>Cancel</Button>
            {/if}
          </div>
        </form>
      {/if}
    </SettingsGroup>
  {:else if busy}
    <p class="text-faint">Loading web settings…</p>
  {/if}
</div>
