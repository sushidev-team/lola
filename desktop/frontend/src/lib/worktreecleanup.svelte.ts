import { DaemonService } from "@bindings/desktop";
import type { WorktreeCandidate } from "@bindings/internal/protocol";
import { store } from "./store.svelte";
import { needsDiscard } from "./projectgit";
export { needsDiscard } from "./projectgit";

// A confirmed batch continues when the user closes and reopens the dialog.
class WorktreeRemoval {
  running = $state(false);
  failures = $state<Record<string, string>>({});

  async remove(batch: WorktreeCandidate[]) {
    if (this.running) return;
    this.running = true;
    this.failures = {};
    let removed = 0;
    try {
      for (const row of batch) {
        try {
          await DaemonService.RemoveCleanupWorktree(row.token, needsDiscard(row));
          removed++;
        } catch (e) {
          this.failures[row.token] = String(e);
        }
      }
      const kept = batch.length - removed;
      store.setFlash(`${removed} removed${kept ? `, ${kept} kept` : ""}`, kept ? "warn" : "good");
      void store.refresh();
    } finally {
      this.running = false;
    }
  }
}

export const worktreeRemoval = new WorktreeRemoval();
