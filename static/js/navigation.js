// The same disclosure holds secondary actions on desktop and the full menu on phones.
function closeMenu(restoreFocus) {
  const menu = document.querySelector(".nav-menu[open]");
  if (!menu) return;
  menu.open = false;
  if (restoreFocus) menu.querySelector("summary").focus();
}

document.addEventListener("keydown", (event) => {
  if (event.key === "Escape") closeMenu(true);
});
document.addEventListener("click", (event) => {
  if (!event.target.closest(".nav-menu") || event.target.closest("a")) closeMenu(false);
});
document.addEventListener("focusin", (event) => {
  if (!event.target.closest(".nav-menu")) closeMenu(false);
});

// Boost and history restoration swap the body but keep the old head.
let pendingStylesheet;
function syncStylesheet() {
  const href = document.querySelector(".app-shell")?.dataset.stylesheet;
  const current = document.head.querySelector('link[rel="stylesheet"]');
  if (!href || !current || pendingStylesheet?.getAttribute("href") === href) return;

  // Keep the working sheet until its replacement loads. A failed request
  // leaves the old URL in place so the next navigation can retry.
  pendingStylesheet?.remove();
  pendingStylesheet = null;
  if (current.getAttribute("href") === href) return;

  const next = current.cloneNode();
  pendingStylesheet = next;
  next.href = href;
  next.onload = next.onerror = (event) => {
    next.onload = next.onerror = null;
    if (pendingStylesheet !== next) return;
    pendingStylesheet = null;
    if (event.type === "load") current.remove();
    else next.remove();
  };
  current.after(next);
}

document.addEventListener("htmx:afterSwap", syncStylesheet);
document.addEventListener("htmx:historyRestore", syncStylesheet);
