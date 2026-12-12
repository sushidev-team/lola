import { TalkService } from "@bindings/desktop";

// Older messages can still reference an image saved in the original worktree.
export function imageRoot(path: string, worktree: string, attachmentRoot?: string): string {
  return attachmentRoot && path.startsWith(attachmentRoot + "/.lola/images/") ? attachmentRoot : worktree;
}

// Preview captures and restored comments can have a path without a composer
// thumbnail. Only read visible tiles, and keep the original out of sentThumbs.
export function previewThumbnail(root: string, path: string, thumbs: Map<string, string>) {
  return (tile: HTMLElement) => {
    if (!root || !path.startsWith(root + "/.lola/images/")) return;
    let active = true;
    async function load() {
      try {
        const src = await TalkService.ReadAttachmentImage(root, path);
        if (!active) return;
        const image = new Image();
        image.src = src;
        await image.decode();
        if (!active || thumbs.has(path)) return;
        const scale = Math.min(1, 288 / Math.max(image.naturalWidth, image.naturalHeight));
        const canvas = document.createElement("canvas");
        canvas.width = Math.max(1, Math.round(image.naturalWidth * scale));
        canvas.height = Math.max(1, Math.round(image.naturalHeight * scale));
        const ctx = canvas.getContext("2d");
        if (!ctx) return;
        ctx.drawImage(image, 0, 0, canvas.width, canvas.height);
        thumbs.set(path, canvas.toDataURL("image/png"));
      } catch {
        // Keep the glyph. The gallery can retry the original on click.
      }
    }
    let observer: IntersectionObserver | undefined;
    if (typeof IntersectionObserver === "undefined") void load();
    else {
      observer = new IntersectionObserver(entries => {
        if (!active || !entries.some(entry => entry.isIntersecting)) return;
        observer?.disconnect();
        void load();
      });
      observer.observe(tile);
    }
    return () => {
      active = false;
      observer?.disconnect();
    };
  };
}
