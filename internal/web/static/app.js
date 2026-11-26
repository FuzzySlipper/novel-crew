// Clicking a highlighted passage shows its item in the side panel; the
// legend hides kinds of highlight; a triage verdict shows the field it needs.
document.addEventListener("click", (e) => {
  const mark = e.target.closest(".prose mark");
  if (!mark) return;
  const ids = (mark.dataset.targets || "").split(" ").filter(Boolean);
  const item = ids.map((id) => document.getElementById(id)).find(Boolean);
  if (!item) return;
  item.scrollIntoView({ behavior: "smooth", block: "center" });
  item.classList.add("flash");
  setTimeout(() => item.classList.remove("flash"), 1500);
});
for (const box of document.querySelectorAll(".legend input[data-hide]")) {
  box.addEventListener("change", () => document.body.classList.toggle("hide-" + box.dataset.hide, !box.checked));
}
function showVerdictFields(select) {
  const row = select.closest(".verdict");
  row.className = "verdict" + (select.value ? " v-" + select.value : "");
}
for (const select of document.querySelectorAll(".verdict-select")) {
  showVerdictFields(select);
  select.addEventListener("change", () => showVerdictFields(select));
}
