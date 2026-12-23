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
