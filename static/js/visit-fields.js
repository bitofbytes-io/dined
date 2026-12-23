// Keep the compact summaries in sync with the actual submitted controls,
// including values restored by the browser and datalist selections.
function refreshSummaries() {
  const menu = document.querySelector(".picker-menu");
  const selected = menu?.querySelector("input:checked + .chip-body");
  if (selected) menu.querySelector("summary").replaceChildren(selected.cloneNode(true));

  const category = document.querySelector("[data-category-label]");
  if (category) category.textContent = category.closest("details").querySelector("select").value;
}

document.addEventListener("input", (event) => {
  if (["category", "restaurant_name", "address", "picker_id"].includes(event.target.name)) {
    refreshSummaries();
  }
});
document.addEventListener("click", (event) => {
  const choice = event.target.closest(".picker-chip");
  if (!choice || !event.detail) return;
  // Wait for the label to activate its radio. Keep the list open for arrow keys.
  const menu = choice.closest(".picker-menu");
  requestAnimationFrame(() => {
    menu.open = false;
    menu.querySelector("summary").focus({ preventScroll: true });
  });
});
document.addEventListener("htmx:load", refreshSummaries);
window.addEventListener("pageshow", refreshSummaries);
refreshSummaries();
