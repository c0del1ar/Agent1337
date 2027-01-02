import { openExternalURL } from "./core";

// Keep user links out of the privileged desktop page. React handles local
// preview buttons and may already have consumed a Markdown link.
export function installDesktopNavigation(doc: Document) {
  function link(event: MouseEvent) {
    if (event.defaultPrevented || !(event.target instanceof Element)) return;
    const anchor = event.target.closest("a[href]");
    if (!anchor) return;
    const href = anchor.getAttribute("href") ?? "";
    if (href.startsWith("#") || (href.startsWith("blob:") && anchor.hasAttribute("download"))) return;
    event.preventDefault();
    if (event.button === 0 || event.button === 1) openExternalURL(href);
  }
  const blockDrop = (event: DragEvent) => event.preventDefault();
  doc.addEventListener("click", link);
  doc.addEventListener("auxclick", link);
  doc.addEventListener("drop", blockDrop);
  return () => {
    doc.removeEventListener("click", link);
    doc.removeEventListener("auxclick", link);
    doc.removeEventListener("drop", blockDrop);
  };
}
