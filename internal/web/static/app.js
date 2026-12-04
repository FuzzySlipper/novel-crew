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
for (const back of document.querySelectorAll("input[data-back]")) {
  back.value = location.pathname + location.search;
}

// A live page listens for the book's changes and redraws its live parts
// (elements with data-live-part and an id) from a fresh copy of itself. A
// part someone is typing in is left alone.
const liveURL = document.body.dataset.live;
if (liveURL && window.EventSource) {
  let pending = null;
  const redraw = async () => {
    pending = null;
    const res = await fetch(location.href, { headers: { "X-Novelist-Live": "1" } });
    if (!res.ok) return;
    const fresh = new DOMParser().parseFromString(await res.text(), "text/html");
    for (const part of document.querySelectorAll("[data-live-part][id]")) {
      if (part.contains(document.activeElement) && document.activeElement !== document.body) continue;
      const next = fresh.getElementById(part.id);
      if (!next || next.innerHTML === part.innerHTML) continue;
      part.replaceWith(next);
      next.classList.add("updated");
    }
  };
  const source = new EventSource(liveURL);
  source.addEventListener("change", () => {
    if (!pending) pending = setTimeout(redraw, 400);
  });
}
