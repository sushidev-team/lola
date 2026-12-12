<script lang="ts">
  import { untrack } from "svelte";
  import { store } from "$lib/store.svelte";
  import { ssh } from "$lib/ssh.svelte";
  import { talk } from "$lib/talk.svelte";
  let { sessionId }: { sessionId: string } = $props();
  const view = $derived(ssh.view(sessionId));
  const session = $derived(store.sessionById(sessionId));

  // The push carries the glance every two seconds, and is always current. A moving lastSeq is
  // the signal to fetch what changed.
  const pushed = $derived(session?.ssh);
  // Only the view is a dependency: a refused topic fetches inside follow(), and that reads state.
  $effect(() => {
    const v = view;
    if (sessionId) return untrack(() => v.follow());
  });
  $effect(() => {
    const conns = pushed?.connections;
    if (conns) view.connections = conns;
  });
  const seq = $derived(pushed?.lastSeq ?? 0);
  // The daemon coming back counts too: no seq moves for that, and a fetch that failed while it was
  // down would otherwise stay failed for good.
  $effect(() => {
    if (view.pushed) return;
    const s = seq;
    const up = store.alive;
    if (!sessionId) return;
    untrack(() => {
      view.resetIfBehind(s);
      if (up || !view.loaded) void view.fetch();
    });
  });
  // While a block runs, its row's preview and clock are worth one read a second.
  const anyRunning = $derived(view.items.some((i) => i.block?.status === "running"));
  $effect(() => {
    if (view.pushed || !anyRunning || !sessionId) return;
    const t = setInterval(() => void view.fetch(), 1000);
    return () => clearInterval(t);
  });
  // "Predates" came from whichever daemon answered last. A restart moves no seq, so nothing else
  // would ask again, and the message would outlive the daemon it was about.
  const predates = $derived(view.predates);
  $effect(() => {
    if (view.pushed || !predates || !sessionId) return;
    const t = setInterval(() => void view.fetch(), 3000);
    return () => clearInterval(t);
  });
  // A prompt is not in the store, so no seq moves when one appears. While a connection comes up,
  // a question is worth one read a second.
  const signingIn = $derived(view.connections.some((c) => c.state === "connecting" || c.state === "authenticating"));
  $effect(() => {
    if (view.pushed || !signingIn || !sessionId) return;
    const t = setInterval(() => void view.fetch(), 1000);
    return () => clearInterval(t);
  });
  $effect(() => {
    if (sessionId) return talk.poll(sessionId);
  });
</script>
