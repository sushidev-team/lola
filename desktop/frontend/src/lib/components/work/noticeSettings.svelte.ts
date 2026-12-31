import type { NoticeLevel } from "$lib/workUpdates";

// Presentation is a preference on this Mac. Changing it never enables a
// manager, changes an automation or opts into macOS notifications.
const key = "lola.managerUpdates";
function readLevel(): NoticeLevel {
  try {
    const saved=localStorage.getItem(key);
    if (saved==="attention" || saved==="off") return saved;
  } catch { /* The in-memory choice is still usable. */ }
  return "all";
}

class NoticeSettings {
  level = $state<NoticeLevel>(readLevel());
  temporary = $state(false);
  set(level: NoticeLevel) {
    this.level=level;
    try {
      localStorage.setItem(key,level);
      this.temporary=false;
    } catch { this.temporary=true; }
  }
}

export const managerNotices = new NoticeSettings();
