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
    const typing = document.activeElement && document.activeElement !== document.body && document.activeElement.matches("input, textarea, select");
    for (const part of document.querySelectorAll("[data-live-part][id]")) {
      if (part.contains(document.activeElement) && document.activeElement !== document.body) continue;
      const next = fresh.getElementById(part.id);
      // The page changed shape (a scene finished, say): draw it again whole.
      if (!next) {
        if (!typing) location.reload();
        return;
      }
      if (next.innerHTML === part.innerHTML) continue;
      part.replaceWith(next);
      next.classList.add("updated");
    }
  };
  const source = new EventSource(liveURL);
  source.addEventListener("change", () => {
    if (!pending) pending = setTimeout(redraw, 400);
  });
}

// Selecting words in a scene's prose attaches the note form to them.
const passageField = document.querySelector("input[data-passage]");
if (passageField) {
  const show = document.querySelector("[data-passage-show]");
  const prose = document.querySelector(".prose");
  document.addEventListener("selectionchange", () => {
    const sel = document.getSelection();
    if (!sel || sel.isCollapsed || !prose || !prose.contains(sel.anchorNode) || !prose.contains(sel.focusNode)) return;
    const text = sel.toString().replace(/\s+/g, " ").trim();
    if (text.length < 3) return;
    passageField.value = text;
    show.textContent = "On: “" + (text.length > 160 ? text.slice(0, 160) + "…" : text) + "”";
    show.classList.add("passage-picked");
  });
}

// The pages are dark unless someone picks light; the choice stays in this
// browser.
const themeToggle = document.querySelector("[data-theme-toggle]");
if (themeToggle) {
  const label = () => { themeToggle.textContent = document.documentElement.dataset.theme === "light" ? "dark" : "light"; };
  label();
  themeToggle.addEventListener("click", () => {
    const light = document.documentElement.dataset.theme !== "light";
    if (light) document.documentElement.dataset.theme = "light";
    else delete document.documentElement.dataset.theme;
    localStorage.setItem("novelist-theme", light ? "light" : "dark");
    label();
  });
}
