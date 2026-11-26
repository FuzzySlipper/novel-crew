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

// A running job's page follows its log until the job ends.
const log = document.getElementById("job-log");
if (log && log.dataset.state === "running") {
  const id = log.dataset.job, book = log.dataset.book;
  const timer = setInterval(async () => {
    const res = await fetch("/jobs/" + id + "/status");
    if (!res.ok) return;
    const job = await res.json();
    log.replaceChildren(...job.lines.map((l) => {
      const li = document.createElement("li");
      const t = document.createElement("span");
      t.className = "dim";
      t.textContent = new Date(l.time).toTimeString().slice(0, 8) + " ";
      li.append(t, l.text);
      return li;
    }));
    log.scrollTop = log.scrollHeight;
    const runs = document.getElementById("job-runs");
    if (job.runs.length) {
      runs.replaceChildren(...job.runs.flatMap((r) => {
        const a = document.createElement("a");
        a.href = "/b/" + book + "/run/" + r;
        a.textContent = r;
        return [a, " "];
      }));
    }
    if (job.state !== "running") {
      clearInterval(timer);
      location.reload();
    }
  }, 1500);
}
