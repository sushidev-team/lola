<script lang="ts">
  import Button from "$lib/components/Button.svelte";
  import Icon from "$lib/components/Icon.svelte";
  import LolaLogo from "$lib/components/LolaLogo.svelte";

  let { offline = false, reload = () => location.reload() }: { offline?: boolean; reload?: () => void } = $props();
  let username = $state("");
  let password = $state("");
  let pending = $state(false);
  let error = $state("");
  let passfield = $state<HTMLInputElement>();

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    if (pending) return;
    pending = true;
    error = "";
    try {
      const result = await fetch("/api/login", {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ username, password }),
      });
      if (result.ok) {
        reload();
        return;
      }
      error = result.status === 429 ? "Too many attempts. Try again in a minute."
        : result.status === 401 ? "Check your username and password."
        : "Sign-in failed. Check the daemon and try again.";
    } catch {
      error = "Can’t reach Lola. Check your connection and try again.";
    } finally {
      password = "";
      pending = false;
    }
    passfield?.focus();
  }
</script>

<main class="grid h-full place-items-center overflow-auto px-6 py-10">
  <div class="w-full max-w-[340px]">
    <LolaLogo class="mb-9 h-8 w-auto" />
    <h1 class="text-xl">{offline ? "Connection lost" : "Sign in to Lola"}</h1>
    <p class="mt-1.5 flex items-center gap-1.5 text-ink-2">
      <Icon name="lock" size={13} class="text-faint" />
      <span class="selectable truncate font-mono text-sm">{location.host}</span>
    </p>
    {#if offline}
      <p class="mt-6 text-ink-2">Check that the daemon is running and this device is on the same network.</p>
      <Button variant="primary" size="md" class="mt-5 h-10! w-full" onclick={reload}>Reconnect</Button>
    {:else}
      <form class="mt-7 grid gap-4" onsubmit={submit}>
        <label class="grid gap-1.5">
          Username
          <input required name="username" autocomplete="username" autocapitalize="none" spellcheck="false"
            maxlength="128" bind:value={username} />
        </label>
        <label class="grid gap-1.5">
          Password
          <input required name="password" type="password" autocomplete="current-password"
            bind:this={passfield} bind:value={password} />
        </label>
        {#if error}<p role="alert" class="text-bad">{error}</p>{/if}
        <Button type="submit" variant="primary" size="md" class="mt-1 h-10! w-full" loading={pending}>
          Sign in <Icon name="arrow-right" size={15} />
        </Button>
      </form>
      <p class="mt-5 text-sm leading-5 text-faint">Signing in gives you full access to the host’s projects and terminals.</p>
    {/if}
  </div>
</main>

<style>
  input {
    width: 100%; height: 40px; padding: 0 12px; border: 1px solid var(--color-edge);
    border-radius: 6px; background: var(--color-panel); color: var(--color-ink);
  }
  input:focus { outline: 2px solid var(--color-accent); outline-offset: 1px; }
  @media (max-width: 600px) { input { font-size: 16px; } }
</style>
