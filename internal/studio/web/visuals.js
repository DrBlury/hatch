// Display helpers shared by Studio and the offline source builder.
const $ = (id) => document.getElementById(id);
export const esc = (value) =>
  String(value ?? "").replace(
    /[&<>"']/g,
    (c) =>
      ({
        "&": "&amp;",
        "<": "&lt;",
        ">": "&gt;",
        '"': "&quot;",
        "'": "&#39;",
      })[c],
  );
const icons = {
  swap: "M3 7h17m-4-4 4 4-4 4M21 17H4l4 4m-4-4 4-4",
  box: "M3 7l9-5 9 5v10l-9 5-9-5V7Zm0 0 9 5 9-5m-9 5v10M7.5 4.5l9 5v4",
  warehouse: "M2 21V8l10-6 10 6v13h-4V11H6v10H2Zm7-3h6m-6-4h6M10 7h4",
  receipt: "M5 22V2l3 2 4-2 4 2 3-2v20l-3-2-4 2-4-2-3 2Zm4-14h6m-6 4h6m-6 4h3",
  rollout:
    "M4 20v-6m0 0 3 3m-3-3-3 3m9 2V9m0 0 3 3m-3-3-3 3m10 7V4m0 0 4 4m-4-4-4 4",
  check: "M5 12l4 4L19 6",
  left: "M20 12H4m7-7-7 7 7 7",
  right: "M4 12h16m-7-7 7 7-7 7",
  lock: "M5 10h14v11H5zM8 10V7a4 4 0 018 0v3m-4 5v2",
  file: "M5 3h10l4 4v14H5zM14 3v5h5m-10 5h6m-6 4h4",
  copy: "M8 8h12v13H8zM15 5V3H4v13h1",
  download: "M12 3v12m-5-5 5 5 5-5M4 16v5h16v-5",
  x: "M6 6l12 12M6 18 18 6",
  plus: "M12 5v14M5 12h14",
  blocks: "M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z",
  folder: "M3 5h7l3 3h8v11H3z",
  key: "M13 11a5 5 0 1 1 0 3L6 21H3v-4l8-8",
  settings: "M3 7h3m5 0h10M3 17h10m5 0h3M6 5h5v4H6zm7 10h5v4h-5z",
  stack: "M2 7l10-5 10 5-10 5L2 7Zm0 5 10 5 10-5M2 17l10 5 10-5",
  route: "M3 10h5v5H3zM16 3h5v5h-5zM16 16h5v5h-5zM8 12.5h4M16 5.5h-4v13h4",
  tab: "M5 5h14v14H5zM5 10h14m-9 0v9",
  terminal: "M3 4h18v16H3zM7 9l3 3-3 3m6 0h4",
  sun: "M8 12a4 4 0 1 0 8 0 4 4 0 1 0-8 0m4-10v2m0 16v2M2 12h2m16 0h2M5 5l1 1m12 12 1 1m0-14-1 1M6 18l-1 1",
  moon: "M20.5 14A9 9 0 0 1 10 3.5 9 9 0 1 0 20.5 14Z",
  play: "M7 4l12 8-12 8z",
  pause: "M8 5v14m8-14v14",
  refresh: "M20 5v6h-6m5-1a8 8 0 1 0 0 6",
};
export const icon = (name) =>
  `<svg class="i" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="${icons[name] || icons.box}"/></svg>`;
export const illustration = `<svg viewBox="0 0 310 198" aria-hidden="true" class="drawing" fill="none" stroke-linecap="round" stroke-linejoin="round">
 <defs>
 <linearGradient id="top" x1="0" x2="1" y1="0" y2="1"><stop stop-color="#ffce96"/><stop offset="1" stop-color="#e5703e"/></linearGradient>
 <linearGradient id="plate"><stop stop-color="#345459"/><stop offset="1" stop-color="#233a3e"/></linearGradient>
 <pattern id="grid" width="38" height="22" patternUnits="userSpaceOnUse" x="3" y="1"><path d="M0 11 19 0l19 11-19 11Z" stroke="#90c2c6" stroke-width=".58" opacity=".21"/></pattern>
 <linearGradient id="fade" x1="0" y1="0" x2="0" y2="1"><stop stop-color="#142326"/><stop offset=".46" stop-color="#142326" stop-opacity="0"/><stop offset=".67" stop-color="#142326" stop-opacity="0"/><stop offset="1" stop-color="#142326"/></linearGradient>
 <g id="layer" stroke-width="1.15" stroke="#75a0a5"><path d="M86 89v11l69 40 69-40V89" fill="#16292c"/><path d="M86 89l69-40 69 40-69 40z" fill="url(#plate)"/><path d="M155 129v11M94 97l22 13m68 7 28-16"/><path d="m122 113 6 3.5m4 2.5 3 1.8" stroke="#90f4d0" stroke-width="2"/></g>
 </defs>
 <path fill="url(#grid)" d="M0 0h310v198H0z"/><path fill="url(#fade)" d="M0 0h310v198H0z"/>
 <g stroke="#648c8d"><path d="M19 93l25 15 24-14 40 22M45 145l32-19 19 11 21-12M290 93l-25 15-24-14-40 22m64 29-32-19-19 11-21-12"/>
 <path stroke="#92efd4" stroke-width="2" class="pulse" d="M19 93l25 15 24-14 40 22L155 142l46-26 40-22 24 14 25-15"/>
 <path stroke="#ffad75" stroke-width="2" class="pulse reverse" d="M45 145l32-19 19 11 21-12 38-23 38 23 21 12 19-11 32 19"/>
 <g fill="#132529" stroke="#90e4ca"><circle cx="19" cy="93" r="3"/><circle cx="290" cy="93" r="3"/></g>
 <g fill="#132529" stroke="#f59d68"><circle cx="45" cy="145" r="3"/><circle cx="265" cy="145" r="3"/></g></g>
 <use href="#layer" y="31"/><use href="#layer" y="6"/>
 <g stroke="#ffae79" stroke-width="1.15"><path d="M86 69v11l69 40 69-40V69" fill="#874023"/><path d="M86 69v11l69 40v-11z" fill="#cf5927"/><path d="M86 69l69-40 69 40-69 40Z" fill="url(#top)"/>
 <path d="M97 69l58-33 58 33-58 34Z" stroke="#723918" stroke-opacity=".4"/></g>
 <g transform="matrix(1.09 .63 -1.09 .63 157 42)" color="#442515"><path fill="currentColor" d="M3 11h34v3H3zM6 7h28v3H6zM11 3h18v3H11zM3 30h34v3H3zM6 34h28v3H6zM11 38h18v3H11z"/>
<path fill="currentColor" fill-rule="evenodd" d="M10 16h20v12H10z M13 18v2.7l2.4 1.3-2.4 1.4V26l6.5-4z M19 23.8V26h7v-2.2z"/></g>
 <g stroke="#faa975" stroke-dasharray="2 4" opacity=".56"><path d="M86 80v38m138-38v38m-69 4v45"/></g></svg>`;
// Only a named chapter leaves the builder, and only on a deliberate click.
// The extracted kit keeps start.html beside its offline walkthrough. The
// standalone build defaults to hatch-start.html and uses the public guide.
export function walkthrough(chapter = "") {
  const title = {
    "": "Walk through one request",
    paste: "See what to paste",
    run: "See the terminal and browser steps",
    compare: "Compare accepted and rejected requests",
  }[chapter];
  const bundled =
    location.protocol === "file:" && location.pathname.endsWith("/start.html");
  const file = bundled ? "first-request.html" : "https://csr.sh/hatch/guide";
  const target = chapter ? file + "#" + chapter : file;
  return `<a class="q-walkthrough" href="${esc(target)}" target="_blank" rel="noopener noreferrer">${esc(title)} <span aria-hidden="true">↗</span><span class="q-sr"> (opens ${bundled ? "the offline guide" : "csr.sh"} in a new tab)</span></a>`;
}
// The same native dialog hosts each panel. Its close event is queued and
// can arrive after another panel has opened. Dispose the old panel before
// replacing its contents, and never close the new panel on a stale event.
let panel;
function disposePanel() {
  const previous = panel;
  panel = undefined;
  previous?.abort();
}
export function dialog(title, body) {
  disposePanel();
  panel = new AbortController();
  $("modal").innerHTML =
    `<button type="button" class="icon" id="dismiss" aria-label="Dismiss dialog">${icon("x")}</button><h2 id="modalHeading">${esc(title)}</h2>` +
    body;
  $("dismiss").onclick = () => $("dialog").close();
  $("dialog").showModal();
  // On desktop the dismiss icon is hidden. Enter should never open an
  // external page just because the user asked for help.
  if (document.activeElement?.matches(".q-walkthrough")) {
    $("modalHeading").tabIndex = -1;
    $("modalHeading").focus();
  }
  $("dialog").scrollTop = 0;
  return panel.signal;
}
export function installControls({ themeStorageKey } = {}) {
  $("dialog").addEventListener("close", () => {
    if (!$("dialog").open) disposePanel();
  });
  // A question can fit at the bottom of the dialog while its whole answer
  // is below the fold. Leave focus on the summary for keyboard users.
  $("modal").addEventListener(
    "toggle",
    ({ target }) => {
      const modal = $("dialog");
      if (
        !modal.open ||
        !target.matches(".q-guide details[open], details.q-extra[open]")
      )
        return;
      const block =
        target.offsetHeight + 20 > modal.clientHeight ? "start" : "nearest";
      target.scrollIntoView({ block, behavior: "instant" });
    },
    true,
  );
  $("close").onclick = () => $("dialog").close();
  const doc = document.documentElement;
  const dark = matchMedia("(prefers-color-scheme: dark)"),
    reduce = matchMedia("(prefers-reduced-motion: reduce)");
  let themeChoice = null;
  if (themeStorageKey) {
    try {
      const saved = localStorage.getItem(themeStorageKey);
      if (saved === "dark" || saved === "light") themeChoice = saved;
    } catch {
      // Some browsers deny storage to a standalone HTML file or private tab.
    }
  }
  function theme(on) {
    doc.dataset.theme = on ? "dark" : "light";
    $("theme").innerHTML = icon(on ? "sun" : "moon");
    $("theme").setAttribute("aria-pressed", String(on));
  }
  function still(on) {
    doc.toggleAttribute("data-still", on);
    const m = $("motion");
    m.hidden = reduce.matches;
    m.innerHTML = icon(on ? "play" : "pause");
    m.title = on ? "Play animation" : "Pause animation";
    m.setAttribute("aria-label", m.title);
  }
  theme(themeChoice ? themeChoice === "dark" : dark.matches);
  still(reduce.matches);
  dark.onchange = (e) => {
    if (!themeChoice) theme(e.matches);
  };
  reduce.onchange = (e) => still(e.matches);
  $("theme").onclick = () => {
    const next = doc.dataset.theme !== "dark";
    if (themeStorageKey) {
      themeChoice = next ? "dark" : "light";
      try {
        localStorage.setItem(themeStorageKey, themeChoice);
      } catch {
        // Keep the manual choice in this tab even when it cannot be saved.
      }
    }
    theme(next);
  };
  $("motion").onclick = () => still(!doc.hasAttribute("data-still"));
  return { still };
}
