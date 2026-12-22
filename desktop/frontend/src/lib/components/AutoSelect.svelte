<script lang="ts">
  import { nav } from "$lib/nav.svelte";
  import { store } from "$lib/store.svelte";
  import { initialSession, visibleRoster } from "$lib/roster";

  // Opens a session when nobody has chosen one. A selection that still exists always wins, also
  // when a filter hides its row: only the first choice is ours to make.
  // This must remain a leaf: the parent cockpit does not track daemon pushes
  // reliably in production WKWebView (see WKWEBVIEW_REACTIVITY).
  $effect(() => {
    // Explicitly opening a terminal wins over a stale session snapshot. A new
    // session can take another push to arrive; never substitute an older row.
    if (nav.focusedTerm || nav.view !== "cockpit") return;
    const pick = store.sessionById(nav.selectedId) ?? initialSession(visibleRoster());
    if (pick) nav.openSession(pick.id);
  });
</script>
