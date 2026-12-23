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

// Boost swaps the body but keeps the old head, even across a deploy.
document.addEventListener("htmx:afterSwap", () => {
  const href = document.querySelector(".app-shell")?.dataset.stylesheet;
  const stylesheet = document.querySelector('link[rel="stylesheet"]');
  if (href && stylesheet && stylesheet.getAttribute("href") !== href) {
    stylesheet.href = href;
  }
});
