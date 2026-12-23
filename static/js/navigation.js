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

// A failed request can leave a sheet with no rules, or one whose rules
// throw a SecurityError. Our same-origin stylesheet always has rules.
function hasStyles(link) {
  try {
    return link.sheet?.cssRules.length > 0;
  } catch {
    return false;
  }
}

// Boost and history restoration swap the body but keep the old head.
let pendingStylesheet;
function syncStylesheet() {
  const href = document.querySelector(".app-shell")?.dataset.stylesheet;
  if (href && pendingStylesheet?.getAttribute("href") === href) return;

  // A restored shell may predate data-stylesheet. Cancel stale work even then.
  pendingStylesheet?.remove();
  pendingStylesheet = null;
  const current = document.head.querySelector('link[rel="stylesheet"]');
  if (!href || !current) return;
  if (current.getAttribute("href") === href && hasStyles(current)) return;

  // Keep the working sheet until its replacement loads.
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
