<script lang="ts">
  import Icon from "$lib/components/Icon.svelte";
  import { onMount } from "svelte";
  import { nav } from "$lib/nav.svelte";
  import { updates } from "$lib/update.svelte";
  import { store } from "$lib/store.svelte";
  import Modal from "$lib/components/Modal.svelte";
  import Button from "$lib/components/Button.svelte";
  import { formatDiskBytes } from "$lib/diskbytes";
  import TimeAgo from "$lib/components/TimeAgo.svelte";

  // Open with a FRESH check every time, not just when nothing was loaded yet.
  // Opening this overlay is the one unambiguous "is there something new?" — and
  // the answer it used to reuse was whatever the launch auto-check saw, which
  // for a long-running app is hours old. `check(true)` also clears the backend's
  // release cache, so the two staleness layers lift together.
  onMount(() => {
    if (!updates.checking) void updates.check(true);
  });

  // Prefer the per-version changelog (current < v <= latest); fall back to the
  // latest release's notes when the intermediate list is empty.
  const notesList = $derived(
    (updates.info?.releases?.length ?? 0) > 0
      ? (updates.info!.releases ?? [])
      : updates.info?.releaseNotes
        ? [
            {
              version: updates.info.latestVersion,
              releaseNotes: updates.info.releaseNotes,
              publishedAt: updates.info.publishedAt,
            },
          ]
        : [],
  );

  // The few Markdown marks our release notes use, drawn as elements. Anything else stays text.
  type Line = { kind: "heading" | "item" | "text"; text: string };
  function noteLines(md: string, version: string): Line[] {
    return md.split(/\r?\n/).map((raw): Line => {
      const line = raw.trim()
        .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1")
        .replace(/\s*\([0-9a-f]{7,40}\)/g, "")
        .replace(/(\*\*|__)(.+?)\1/g, "$2")
        .replace(/`([^`]+)`/g, "$1");
      const heading = line.match(/^#{1,6}\s+(.*)$/);
      if (heading) return { kind: "heading", text: heading[1] };
      const item = line.match(/^[*-]\s+(.*)$/);
      return item ? { kind: "item", text: item[1] } : { kind: "text", text: line };
    }).filter((l) => l.text && !(l.kind === "heading" && l.text.replace(/^v/, "").startsWith(version)));
  }

  const pct = $derived(Math.round(updates.progress?.percentage ?? 0));
</script>

<Modal title="Software update" onClose={() => nav.closeOverlay()} width="620px">
  {#if updates.checking && !updates.info}
    <div class="py-6 text-center text-faint" role="status">Checking for updates…</div>
  {:else if updates.error && !updates.info}
    <div class="grid gap-2 py-4" role="alert">
      <p class="text-ink">Lola could not check for updates.</p>
      <p class="selectable wrap-anywhere text-sm text-faint">{updates.error}</p>
    </div>
  {:else if !updates.available}
    <div class="flex flex-col gap-2 py-4 text-center">
      <span class="flex items-center justify-center gap-1.5 text-ink"><Icon name="check" size={16} class="text-good" />Lola is up to date</span>
      <span class="num text-sm text-faint">Version {updates.info?.currentVersion || updates.version}</span>
    </div>
  {:else if !updates.installable}
    <!-- A newer version is out but carries no macOS build yet: the release is
         published minutes before its signed+notarized DMG is attached, and that
         job can also fail outright. Saying so is the whole point — the previous
         version of this screen showed "up to date" here. -->
    <div class="flex flex-col gap-2 py-4 text-center">
      <span class="text-ink">
        v{updates.info?.latestVersion} is out, with no macOS build attached yet
      </span>
      <span class="num text-sm text-faint">
        You run v{updates.info?.currentVersion || updates.version}. The build is signed and notarized after the
        release is published, which takes a few minutes.
      </span>
    </div>
  {:else}
    <div class="flex flex-col gap-3">
      <div class="num flex items-baseline gap-2">
        <!-- text-xl is the ceiling and brings its own 600: the version you are
             being offered is the one thing this dialog is about. -->
        <span class="text-xl text-ink">v{updates.info?.latestVersion}</span>
        <span class="text-sm text-faint">You run v{updates.info?.currentVersion || updates.version}{updates.info?.assetSize ? ` · ${formatDiskBytes(updates.info.assetSize)} download` : ""}</span>
        {#if updates.info?.publishedAt}
          <TimeAgo at={updates.info.publishedAt} hint="Published" class="ml-auto text-sm text-faint" />
        {/if}
      </div>

      {#if notesList.length}
        <div class="flex flex-col gap-5 border-t border-edge/70 pt-4">
          {#each notesList as r (r.version)}
            <div>
              {#if notesList.length > 1}<h3 class="num mb-2 text-lg text-ink">v{r.version}</h3>{/if}
              {#if r.releaseNotes}
                <div class="copy selectable grid gap-1.5">
                  {#each noteLines(r.releaseNotes, r.version) as line}
                    {#if line.kind === "heading"}<h4 class="mt-2 font-medium text-ink first:mt-0">{line.text}</h4>
                    {:else if line.kind === "item"}<p class="relative pl-4 text-ink-2"><span class="absolute top-[0.6em] left-1 size-1 rounded-full bg-faint" aria-hidden="true"></span>{line.text}</p>
                    {:else}<p class="text-ink-2">{line.text}</p>{/if}
                  {/each}
                </div>
              {:else}
                <p class="text-sm text-faint">No release notes.</p>
              {/if}
            </div>
          {/each}
        </div>
      {/if}

      {#if updates.downloading}
        <div class="flex flex-col gap-1">
          <div class="h-2 overflow-hidden rounded bg-sel/60">
            <div class="h-full bg-accent transition-[width] duration-150" style="width:{pct}%"></div>
          </div>
          <div class="num text-sm text-faint">
            Downloading… {pct}%
            {#if updates.progress?.totalBytes}
              · {formatDiskBytes(updates.progress.downloadedBytes)} / {formatDiskBytes(updates.progress.totalBytes)}
            {/if}
          </div>
        </div>
      {:else if updates.dmgPath}
        <div class="flex items-center gap-1.5 text-ink"><Icon name="check" size={14} class="text-good" />Downloaded and ready to install</div>
      {/if}

      {#if updates.error}
        <div class="flex items-start gap-1.5 text-ink" role="alert"><Icon name="circle-x" size={14} class="mt-0.5 text-bad" /><span class="wrap-anywhere">{updates.error}</span></div>
      {/if}
    </div>
  {/if}

  {#snippet footer()}
    <div class="flex items-center gap-2">
      {#if updates.available && !updates.installable}
        {#if updates.info?.browserURL}
          <Button variant="secondary" size="md" onclick={() => store.openURL(updates.info!.browserURL)}>
            Open release page
          </Button>
        {/if}
        <Button size="md" disabled={updates.checking} onclick={() => updates.check(true)}>
          {updates.checking ? "Checking…" : "Check again"}
        </Button>
        <span class="num ml-auto text-sm text-faint">v{updates.version}</span>
      {:else if updates.installable}
        {#if updates.installing}
          <span class="text-faint">Installing. The app will restart.</span>
        {:else if updates.dmgPath}
          <span class="text-sm text-faint">Lola quits and reopens on the new version.</span>
          <Button variant="primary" size="md" class="ml-auto" onclick={() => updates.install()}>Install and restart</Button>
        {:else if updates.downloading}
          <span class="text-faint">Downloading…</span>
        {:else}
          <Button
            class="-ml-3.5"
            size="md"
            onclick={() => {
              void updates.skip();
              nav.closeOverlay();
            }}>Skip this version</Button
          >
          <Button size="md" class="ml-auto" onclick={() => nav.closeOverlay()}>Later</Button>
          <Button variant="primary" size="md" onclick={() => updates.download()}>Download</Button>
        {/if}
      {:else}
        <Button variant="secondary" size="md" disabled={updates.checking} onclick={() => updates.check(true)}>
          {updates.checking ? "Checking…" : "Check again"}
        </Button>
        <span class="num ml-auto text-sm text-faint">v{updates.version}</span>
      {/if}
    </div>
  {/snippet}
</Modal>
