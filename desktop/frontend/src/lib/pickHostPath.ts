import { ConfigService } from "@bindings/desktop";
import { browserUI } from "./browser";
import { mount, unmount } from "svelte";

export async function pickHostPath(start: string, kind: "folder" | "file" = "folder"): Promise<string> {
  if (!browserUI) return kind === "folder" ? ConfigService.PickFolder(start) : ConfigService.PickFile(start);
  // A file input would select a file on the browser device, not on the host.
  const { default: HostPath } = await import("./components/HostPath.svelte");
  return new Promise(resolve => {
    const dialog = mount(HostPath, {
      target: document.body,
      props: { start, kind, done: (value: string) => { void unmount(dialog); resolve(value); } },
    });
  });
}
