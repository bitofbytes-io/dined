// "Find on Google" on the log form. Its fields and buttons belong to the dine
// form (form="log-form") so a lookup posts the dine in progress with it; Enter
// in a lookup field presses that field's own button instead of saving the dine.
function handleLookupKeydown(event) {
  if (event.key !== "Enter" || event.isComposing || !event.target.matches || !event.target.matches("[data-log-lookup-field]")) return;
  var row = event.target.closest("[data-log-lookup-row]");
  var button = row ? row.querySelector("[data-log-lookup]") : null;
  if (!button) return;
  event.preventDefault();
  button.click();
}

document.addEventListener("keydown", handleLookupKeydown);
