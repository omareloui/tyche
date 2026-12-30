// entryMenuMove moves the focus to the next (dir 1) or previous (-1) item of
// a components.EntryMenu, wrapping around.
function entryMenuMove(menu, dir) {
  const items = [...menu.querySelectorAll("[role=menuitem]")];
  if (!items.length) return;
  const i = items.indexOf(document.activeElement);
  items[(i + dir + items.length) % items.length].focus();
}

// entryMenuFit moves an opened components.EntryMenuAt up when it runs past
// the screen's bottom or the phones' bottom nav: above its anchor (its
// positioned ancestor) when that's a small trigger and it fits there, else
// just enough to fit.
function entryMenuFit(menu) {
  menu.style.translate = "";
  const gap = 8;
  const nav = document.querySelector("[data-bottom-nav]");
  const navTop = nav?.getClientRects().length ? nav.getBoundingClientRect().top : window.innerHeight;
  const limit = Math.min(window.innerHeight, navTop) - gap;
  const rect = menu.getBoundingClientRect();
  const height = menu.offsetHeight;
  if (rect.top + height <= limit) return;

  const header = document.querySelector("header");
  const minTop = Math.max(gap, header ? header.getBoundingClientRect().bottom + gap : gap);
  const anchor = menu.offsetParent?.getBoundingClientRect();
  let top = limit - height;
  if (anchor && anchor.height <= 64 && anchor.top - height - 4 >= minTop) top = anchor.top - height - 4;
  menu.style.translate = `0 ${Math.max(top, minTop) - rect.top}px`;
}

// askConfirm asks question through components.ConfirmDialog instead of the
// browser's confirm(), resolving to whether it got confirmed. The question
// is split at its first "? ", the rest shown as details. label names the
// confirm button, danger makes it red, del shows a trash icon.
function askConfirm(question, { label = "Confirm", danger = false, del = false } = {}) {
  const dialog = document.getElementById("confirm-dialog");
  if (!dialog?.showModal) return Promise.resolve(confirm(question));

  const i = question.indexOf("? ");
  dialog.querySelector("#confirm-title").textContent = i === -1 ? question : question.slice(0, i + 1);
  dialog.querySelector("#confirm-details").textContent = i === -1 ? "" : question.slice(i + 2);
  dialog.querySelector("#confirm-ok").textContent = label;
  dialog.toggleAttribute("data-danger", danger || del);
  dialog.toggleAttribute("data-delete", del);

  dialog.returnValue = "";
  return new Promise((resolve) => {
    dialog.addEventListener(
      "close",
      () => {
        // Escape closing it shouldn't reach what's under it on keyup (e.g.
        // the transaction drawer, cancelling its edit form).
        dialog.dataset.closedAt = Date.now();
        resolve(dialog.returnValue === "ok");
      },
      { once: true },
    );
    dialog.showModal();
    dialog.querySelector("#confirm-ok").focus();
  });
}

// confirmJustClosed reports if the confirm dialog closed a moment ago.
function confirmJustClosed() {
  const at = Number(document.getElementById("confirm-dialog")?.dataset.closedAt ?? 0);
  return Date.now() - at < 300;
}

// hx-confirm asks through askConfirm. On the confirming element,
// data-confirm-label names the confirm button (else "Delete" for hx-delete,
// "Confirm" otherwise) and data-confirm-danger makes it red.
document.addEventListener("htmx:confirm", (e) => {
  const question = e.detail.question;
  if (!question || !document.getElementById("confirm-dialog")?.showModal) return;
  e.preventDefault();

  const elt = e.detail.elt;
  const del = e.detail.verb === "delete";
  askConfirm(question, {
    label: elt.dataset.confirmLabel || (del ? "Delete" : "Confirm"),
    danger: "confirmDanger" in elt.dataset,
    del,
  }).then((ok) => ok && e.detail.issueRequest(true));
});

// Inputs re-rendered by the server as they're typed in (the amounts' keyup
// posts, e.g. /tx-inputs) would get back the value sent once the answer
// lands, losing what was typed meanwhile (hx-sync aborts the older requests
// of those keystrokes). The text inputs of the target
// are noted when the request leaves; the ones typed in since keep their
// value (and caret) through the swap, then fire their trigger again so
// what the server derives from them (a transfer's received amount) follows.
(() => {
  const typed = "input[id]:not([type=hidden],[type=checkbox],[type=radio],[type=file]), textarea[id]";
  const sent = new WeakMap();
  const edits = new WeakMap();

  document.addEventListener("htmx:beforeRequest", (e) => {
    const { target, xhr } = e.detail;
    if (!target || !xhr) return;
    const values = new Map();
    target.querySelectorAll(typed).forEach((i) => values.set(i, i.value));
    if (target.matches(typed)) values.set(target, target.value);
    sent.set(xhr, values);
  });

  document.addEventListener("htmx:beforeSwap", (e) => {
    const values = sent.get(e.detail.xhr);
    if (!values) return;
    const edited = [];
    values.forEach((v, i) => {
      if (!i.isConnected || i.value === v) return;
      const focused = document.activeElement === i;
      edited.push({ id: i.id, value: i.value, focused, start: focused ? i.selectionStart : null, end: focused ? i.selectionEnd : null });
    });
    if (edited.length) edits.set(e.detail.xhr, edited);
  });

  // afterSwap fires once per element swapped in: restore on the first.
  document.addEventListener("htmx:afterSwap", (e) => {
    const edited = edits.get(e.detail.xhr);
    if (!edited) return;
    edits.delete(e.detail.xhr);
    for (const { id, value, focused, start, end } of edited) {
      const i = document.getElementById(id);
      if (!i || i.value === value) continue;
      i.value = value;
      if (focused) {
        i.focus();
        try {
          i.setSelectionRange(start, end);
        } catch {}
      }
      const trigger = i.getAttribute("hx-trigger") ?? "";
      for (const ev of ["keyup", "input"]) {
        if (new RegExp(`(^|[\\s,])${ev}\\b`).test(trigger)) htmx.trigger(i, ev);
      }
    }
  });
})();

// Clicking the backdrop (outside the dialog's box) cancels.
document.addEventListener("click", (e) => {
  const dialog = e.target;
  if (dialog.id !== "confirm-dialog" || !dialog.open) return;
  const r = dialog.getBoundingClientRect();
  const inside = e.clientX >= r.left && e.clientX <= r.right && e.clientY >= r.top && e.clientY <= r.bottom;
  if (!inside) dialog.close("cancel");
});

// Page switches (the navbar's boosted links) show a top bar at once, then
// blur the page with a spinner if slow. The bar and spinner live on <html>,
// out of the swapped <body>.
(() => {
  const root = document.documentElement;
  const bar = document.createElement("div");
  bar.id = "nav-progress";
  bar.setAttribute("aria-hidden", "true");
  const loading = document.createElement("div");
  loading.id = "nav-loading";
  loading.setAttribute("role", "status");
  loading.setAttribute("aria-live", "polite");
  loading.innerHTML = '<span class="nav-spinner" aria-hidden="true"></span><span class="nav-loading-text">Loading</span>';
  root.append(bar, loading);

  let slow;
  const done = () => {
    clearTimeout(slow);
    delete root.dataset.navigating;
    document.querySelectorAll(".nav-pending").forEach((a) => a.classList.remove("nav-pending"));
  };

  document.addEventListener("htmx:beforeRequest", (e) => {
    if (!e.detail.boosted) return;
    done();
    root.dataset.navigating = "";
    slow = setTimeout(() => (root.dataset.navigating = "slow"), 150);
    if (e.detail.elt.tagName === "A") e.detail.elt.classList.add("nav-pending");
  });
  // The request's element is detached by the swap, so its afterRequest
  // never reaches the document: the swap (on <body>) ends it instead.
  for (const ev of ["htmx:afterSwap", "htmx:afterRequest", "htmx:sendError", "htmx:timeout", "htmx:historyRestore"]) {
    document.addEventListener(ev, (e) => {
      if (ev === "htmx:historyRestore" || e.detail.boosted) done();
    });
  }
  addEventListener("pageshow", done);

  // Actions (any request but a GET) slower than a moment show the bar too,
  // without the blur. Counted by their xhr, as their element may be swapped
  // out before afterRequest.
  let busy = 0;
  let busyTimer;
  document.addEventListener("htmx:beforeSend", (e) => {
    const xhr = e.detail.xhr;
    if (e.detail.boosted || e.detail.requestConfig?.verb === "get" || !xhr) return;
    if (busy++ === 0) busyTimer = setTimeout(() => (root.dataset.busy = ""), 150);
    xhr.addEventListener("loadend", () => {
      if (--busy > 0) return;
      clearTimeout(busyTimer);
      delete root.dataset.busy;
    });
  });
})();

// components.HoverPopup hangs right-aligned under its group (group/popup), so on narrow
// screens it can overflow the left edge (or the right one): shift it back in
// when its group is hovered or focused. In a scrolling box (e.g. a table's
// overflow-x-auto) that would cut its bottom off, it opens above its group.
(() => {
  const margin = 8;
  const flipStyles = { top: "auto", bottom: "100%", paddingTop: "0", paddingBottom: "0.5rem", transformOrigin: "bottom right" };
  const clipper = (el) => {
    for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) {
      const { overflowX, overflowY } = getComputedStyle(p);
      if (overflowX !== "visible" || overflowY !== "visible") return p;
    }
    return null;
  };
  const flip = (group, popup) => {
    for (const k in flipStyles) popup.style[k] = "";
    const box = clipper(group);
    if (!box) return;
    const g = group.getBoundingClientRect();
    const b = box.getBoundingClientRect();
    const h = popup.offsetHeight;
    if (g.bottom + h > b.bottom && g.top - h >= Math.max(b.top, 0)) Object.assign(popup.style, flipStyles);
  };
  const fit = (e) => {
    const group = e.target.closest?.(".group\\/popup");
    const popup = group?.querySelector(":scope [data-hover-popup]");
    if (!popup || popup.closest(".group\\/popup") !== group) return;
    flip(group, popup);
    popup.style.translate = "";
    // Measured unscaled: it may be mid scale-in, pinned at its top-right.
    const right = popup.getBoundingClientRect().right;
    const left = right - popup.offsetWidth;
    const vw = document.documentElement.clientWidth;
    let dx = 0;
    if (left < margin) dx = margin - left;
    else if (right > vw - margin) dx = vw - margin - right;
    if (dx) popup.style.translate = `${dx}px 0`;
  };
  document.addEventListener("mouseover", fit);
  document.addEventListener("focusin", fit);
})();

// The budget summary (categories page) hides categories per browser: their
// ids (or "none" for uncategorized) are kept in localStorage and sent as
// `hide` whenever it renders.
const budgetHiddenKey = "tyche:budget-hidden";

function budgetHidden() {
  try {
    const ids = JSON.parse(localStorage.getItem(budgetHiddenKey));
    return Array.isArray(ids) ? ids : [];
  } catch {
    return [];
  }
}

// The budget summary's sections (the burn-up + bars, the categories without
// a budget) start collapsed, then stay as last left.
const budgetOpenKey = "tyche:budget-open";

function budgetOpenSections() {
  try {
    const keys = JSON.parse(localStorage.getItem(budgetOpenKey));
    return Array.isArray(keys) ? keys : [];
  } catch {
    return [];
  }
}

function budgetSectionOpen(key) {
  return budgetOpenSections().includes(key);
}

function setBudgetSectionOpen(key, open) {
  const keys = budgetOpenSections().filter((k) => k !== key);
  if (open) keys.push(key);
  try {
    localStorage.setItem(budgetOpenKey, JSON.stringify(keys));
  } catch {}
}

// It counts the categories without a budget against the budgets or not, as
// last toggled in this browser.
const budgetUnbudgetedKey = "tyche:budget-unbudgeted";

function budgetUnbudgeted() {
  try {
    return localStorage.getItem(budgetUnbudgetedKey) === "1";
  } catch {
    return false;
  }
}

// budgetParams are the budget summary's (and the dashboard's budget pace)
// per-browser options, as query params.
function budgetParams() {
  return { hide: budgetHidden().join(","), unbudgeted: budgetUnbudgeted() ? "1" : "" };
}

function loadBudgetSummary(month) {
  const params = new URLSearchParams({ month, ...budgetParams() });
  htmx.ajax("GET", `/categories/budget?${params}`, {
    target: "#categories-budget",
    swap: "outerHTML",
  });
}

document.addEventListener("click", (e) => {
  const summary = e.target.closest("[data-budget-summary]");
  if (!summary) return;

  const nav = e.target.closest("[data-budget-month]");
  if (nav) {
    loadBudgetSummary(nav.dataset.budgetMonth);
    return;
  }

  if (e.target.closest("[data-budget-unbudgeted]")) {
    try {
      localStorage.setItem(budgetUnbudgetedKey, budgetUnbudgeted() ? "0" : "1");
    } catch {}
    loadBudgetSummary(summary.dataset.month);
    return;
  }

  const toggle = e.target.closest("[data-budget-toggle]");
  if (!toggle) return;
  const id = toggle.dataset.budgetToggle;
  const ids = budgetHidden();
  const i = ids.indexOf(id);
  if (i === -1) ids.push(id);
  else ids.splice(i, 1);
  try {
    localStorage.setItem(budgetHiddenKey, JSON.stringify(ids));
  } catch {}
  loadBudgetSummary(summary.dataset.month);
});

// The counterparties summary hides merchants per browser the same way, their
// ids kept in localStorage and sent as `hide`.
const cpSummaryHiddenKey = "tyche:cp-summary-hidden";

function cpSummaryHidden() {
  try {
    const ids = JSON.parse(localStorage.getItem(cpSummaryHiddenKey));
    return Array.isArray(ids) ? ids : [];
  } catch {
    return [];
  }
}

function loadCpSummary(month) {
  const params = new URLSearchParams({ month, hide: cpSummaryHidden().join(",") });
  htmx.ajax("GET", `/counterparties/summary?${params}`, {
    target: "#counterparties-summary",
    swap: "outerHTML",
  });
}

document.addEventListener("click", (e) => {
  const summary = e.target.closest("[data-cp-summary]");
  if (!summary) return;

  const nav = e.target.closest("[data-cp-summary-month]");
  if (nav) {
    loadCpSummary(nav.dataset.cpSummaryMonth);
    return;
  }

  const toggle = e.target.closest("[data-cp-summary-toggle]");
  if (!toggle) return;
  const id = toggle.dataset.cpSummaryToggle;
  const ids = cpSummaryHidden();
  const i = ids.indexOf(id);
  if (i === -1) ids.push(id);
  else ids.splice(i, 1);
  try {
    localStorage.setItem(cpSummaryHiddenKey, JSON.stringify(ids));
  } catch {}
  loadCpSummary(summary.dataset.month);
});

// The accounts summary's options per browser: counting the accounts out of
// the balance ("excluded", "goals"), leaving out the budgets' left
// ("budget"), kept in localStorage and sent as `with`.
const accSummaryWithKey = "tyche:acc-summary-with";

function accSummaryWith() {
  try {
    const keys = JSON.parse(localStorage.getItem(accSummaryWithKey));
    return Array.isArray(keys) ? keys : [];
  } catch {
    return [];
  }
}

// The currency the accounts summary's net worth over time is shown in (a
// code, empty for the default currency), per browser.
const accSummaryInKey = "tyche:acc-summary-in";

function accSummaryIn() {
  try {
    return localStorage.getItem(accSummaryInKey) || "";
  } catch {
    return "";
  }
}

// accSummaryParams are the accounts summary's options (hx-vals of its
// requests and of the dashboard's net worth).
// How far back its net worth over time goes: months, "all", or empty for
// the default, per browser.
const accSummaryMonthsKey = "tyche:acc-summary-months";

function accSummaryMonths() {
  try {
    return localStorage.getItem(accSummaryMonthsKey) || "";
  } catch {
    return "";
  }
}

function accSummaryParams() {
  return { with: accSummaryWith().join(","), in: accSummaryIn(), months: accSummaryMonths() };
}

// reloadAccSummary asks for the summary again with its options, from its
// element (hx-sync="this:replace"): a click while one is loading (rates of
// past days may be fetched) cancels it, so no answer lands on a summary
// already replaced.
function reloadAccSummary() {
  const el = document.getElementById("accounts-summary");
  if (!el) return;
  // Its options go as its hx-vals (accSummaryParams).
  htmx.ajax("GET", "/accounts/summary", {
    source: el,
    target: el,
    swap: "outerHTML",
  });
}

document.addEventListener("click", (e) => {
  const toggle = e.target.closest("[data-acc-summary] [data-acc-summary-with]");
  if (!toggle) return;
  const key = toggle.dataset.accSummaryWith;
  const keys = accSummaryWith().filter((k) => k !== key);
  if (toggle.getAttribute("aria-pressed") !== "true") keys.push(key);
  try {
    localStorage.setItem(accSummaryWithKey, JSON.stringify(keys));
  } catch {}
  reloadAccSummary();
});

document.addEventListener("click", (e) => {
  const toggle = e.target.closest("[data-acc-summary] [data-acc-summary-months]");
  if (!toggle || toggle.getAttribute("aria-pressed") === "true") return;
  try {
    localStorage.setItem(accSummaryMonthsKey, toggle.dataset.accSummaryMonths);
  } catch {}
  reloadAccSummary();
});

document.addEventListener("click", (e) => {
  const toggle = e.target.closest("[data-acc-summary] [data-acc-summary-in]");
  if (!toggle || toggle.getAttribute("aria-pressed") === "true") return;
  try {
    if (toggle.dataset.accSummaryIn) localStorage.setItem(accSummaryInKey, toggle.dataset.accSummaryIn);
    else localStorage.removeItem(accSummaryInKey);
  } catch {}
  reloadAccSummary();
});

// How far back an account details' balance chart goes, per browser (months,
// "all", or empty for the default): kept on a pick of its range, sent with
// every request of the details.
const accDetailsMonthsKey = "tyche:acc-details-months";

document.addEventListener("click", (e) => {
  const toggle = e.target.closest("[data-acc-details-months]");
  if (!toggle) return;
  try {
    localStorage.setItem(accDetailsMonthsKey, toggle.dataset.accDetailsMonths);
  } catch {}
});

document.addEventListener("htmx:configRequest", (e) => {
  if (e.detail.verb !== "get" || !/^\/accounts\/[^/]+\/details$/.test(e.detail.path.split("?")[0])) return;
  let months = "";
  try {
    months = localStorage.getItem(accDetailsMonthsKey) || "";
  } catch {}
  if (months) e.detail.parameters.months = months;
});

// Tooltips holding amounts (title) swap to their data-hidden-title while the
// navbar's eye toggle hides the amounts, set on hover before they show.
document.addEventListener(
  "mouseover",
  (e) => {
    const el = e.target.closest?.("[data-hidden-title]");
    if (!el) return;
    el.dataset.shownTitle ??= el.title;
    el.title = document.documentElement.hasAttribute("data-hide-amounts")
      ? el.dataset.hiddenTitle
      : el.dataset.shownTitle;
  },
  true,
);

// createFormFromURL opens a page's create form (layouts.WithCreateForm) when
// its url has ?new, e.g. from the PWA's shortcuts or reloading with it open
// (drawerHistory keeps it in the url meanwhile).
function createFormFromURL(data) {
  if (new URL(location.href).searchParams.has("new")) data.openCreateForm = true;
}

// The service worker (sw.js) only caches static files and the offline page.
if ("serviceWorker" in navigator) {
  window.addEventListener("load", () => navigator.serviceWorker.register("/sw.js").catch(() => {}));
}

// installPrompt is the browser's deferred install prompt, shown by the user
// menu's "Install app" (components.Navbar) while the browser offers one.
// Browsers without it (iOS, already installed) never show the item.
let installPrompt = null;
window.addEventListener("beforeinstallprompt", (e) => {
  e.preventDefault();
  installPrompt = e;
  window.dispatchEvent(new CustomEvent("install-available", { detail: true }));
});
window.addEventListener("appinstalled", () => {
  installPrompt = null;
  window.dispatchEvent(new CustomEvent("install-available", { detail: false }));
});

function canInstall() {
  return installPrompt !== null;
}

async function installApp() {
  if (!installPrompt) return;
  const p = installPrompt;
  installPrompt = null;
  window.dispatchEvent(new CustomEvent("install-available", { detail: false }));
  p.prompt();
  await p.userChoice;
}

// settingsForm keeps a settings card's Save button disabled until its form
// differs from how the card loaded (settings.templ).
document.addEventListener("alpine:init", () => {
  // infoTip is a details tooltip shown on hover or focus and toggled by a
  // tap: its panel (x-ref="panel", fixed) placed under its button
  // (x-ref="button"), kept inside the viewport, above the button when
  // there's no room below. Scrolling closes it.
  Alpine.data("infoTip", () => ({
    open: false,
    shown: false,
    show() {
      this.shown = true;
      this.$nextTick(() => this.place());
    },
    hide() {
      if (!this.open) this.shown = false;
    },
    toggle() {
      this.open = !this.open;
      this.shown = this.open;
      if (this.open) this.$nextTick(() => this.place());
    },
    close() {
      this.open = this.shown = false;
    },
    place() {
      const b = this.$refs.button.getBoundingClientRect();
      const p = this.$refs.panel;
      const gap = 8;
      const vw = document.documentElement.clientWidth;
      const w = Math.min(p.offsetWidth, vw - 2 * gap);
      const left = Math.max(gap, Math.min(b.left, vw - w - gap));
      let top = b.bottom + 6;
      if (top + p.offsetHeight > window.innerHeight - gap && b.top - p.offsetHeight - 6 > gap) {
        top = b.top - p.offsetHeight - 6;
      }
      p.style.left = `${left}px`;
      p.style.top = `${top}px`;
    },
  }));

  Alpine.data("settingsForm", () => ({
    pristine: null,
    dirty: false,

    init() {
      // After the nested inputs' init, e.g. x-mask formatting the amount.
      setTimeout(() => {
        this.pristine = this.state();
      });
    },

    state() {
      const form = this.$root.querySelector("form");
      return form ? new URLSearchParams(new FormData(form)).toString() : "";
    },

    check() {
      this.dirty = this.pristine !== null && this.state() !== this.pristine;
    },
  }));
});

// setPlanStart starts the "Plan it" drawer's saving on day (yyyy-mm-dd),
// e.g. from the result's "after <goal>" buttons.
function setPlanStart(day) {
  const el = document.querySelector("#afford [data-plan-starts-on]");
  if (!el) return;
  el.value = day;
  el.dispatchEvent(new Event("change", { bubbles: true }));
}

// goalsPage is the goals page's tabs (goals.templ): the open one, kept in the
// url as ?tab= (none = the goals), and the counts on them, recounted from the
// cards after every swap as goals and wishes come and go out of band.
document.addEventListener("alpine:init", () => {
  Alpine.data("goalsPage", (tab = "goals") => ({
    tab,
    openCreateForm: false,
    openWishForm: false,
    counts: { goals: 0, wishlist: 0 },

    init() {
      // ?new is the goal's create form.
      if (new URL(location.href).searchParams.has("new")) this.setTab("goals");
      // A card swapped in place moves to its section (data-section) when
      // it changed, e.g. a plan starting later.
      this.resection = () => {
        for (const card of document.querySelectorAll("#goals-list [data-goal][data-section]")) {
          const grid = document.getElementById(`goals-${card.dataset.section}`);
          if (grid && card.parentElement !== grid) grid.prepend(card);
        }
      };
      document.addEventListener("htmx:afterSettle", this.resection);
      this.recount = () => {
        this.counts.goals = document.querySelectorAll("#goals-active [data-goal], #goals-planned [data-goal]").length;
        this.counts.wishlist = document.querySelectorAll("#wishlist [data-wl][data-waiting]").length;
      };
      this.recount();
      document.addEventListener("htmx:afterSettle", this.recount);
    },

    destroy() {
      document.removeEventListener("htmx:afterSettle", this.recount);
      document.removeEventListener("htmx:afterSettle", this.resection);
    },

    setTab(t) {
      this.tab = t;
      const url = new URL(location.href);
      if (t === "goals") url.searchParams.delete("tab");
      else url.searchParams.set("tab", t);
      history.replaceState(history.state, "", url);
    },
  }));
});

// chartScrub shows a chart's tooltips under a finger on touch screens, where
// group-hover never applies (Tailwind's hover needs a hover-capable pointer):
// touching or dragging across the chart marks the target under the finger
// `is-active` (its tooltip shown by group-[.is-active]), kept a moment after
// lifting it. Its children are the targets, side by side, or a grid's cells
// row by row with data-scrub-cols; touch-pan-y on it leaves vertical drags to
// scrolling (cancelling the scrub).
document.addEventListener("alpine:init", () => {
  // toastSwipe swipes a toast away on touch screens: sideways or down past a
  // threshold (or a flick) dismisses it, less springs it back. It tells its
  // toast through events on it: toast-hold when a swipe starts (e.g. to stop
  // its timer), toast-release when it springs back, toast-dismiss when gone.
  Alpine.data("toastSwipe", () => ({
    drag: null,

    swipe: {
      "@pointerdown"(e) {
        if (e.pointerType === "mouse" || e.target.closest("button")) return;
        this.drag = { id: e.pointerId, x: e.clientX, y: e.clientY, dx: 0, dy: 0, t: Date.now() };
        this.$dispatch("toast-hold");
      },
      "@pointermove"(e) {
        const d = this.drag;
        if (!d || e.pointerId !== d.id) return;
        d.dx = e.clientX - d.x;
        d.dy = Math.max(0, e.clientY - d.y);
        if (!d.moving && Math.hypot(d.dx, d.dy) < 6) return;
        if (!d.moving) {
          d.moving = true;
          this.$el.setPointerCapture?.(e.pointerId);
          this.$el.style.transition = "none";
        }
        const sideways = Math.abs(d.dx) > d.dy;
        d.axis = sideways ? "x" : "y";
        const off = sideways ? Math.abs(d.dx) : d.dy;
        this.$el.style.transform = sideways ? `translateX(${d.dx}px)` : `translateY(${d.dy}px)`;
        this.$el.style.opacity = String(Math.max(0.2, 1 - off / 220));
      },
      "@pointerup"(e) {
        this.end(e);
      },
      "@pointercancel"(e) {
        this.end(e, true);
      },
    },

    end(e, cancel) {
      const d = this.drag;
      if (!d || e.pointerId !== d.id) return;
      this.drag = null;
      const el = this.$el;
      if (!d.moving) return this.$dispatch("toast-release");
      const off = d.axis === "x" ? Math.abs(d.dx) : d.dy;
      const fast = off / Math.max(1, Date.now() - d.t) > 0.5;
      el.style.transition = "transform 0.18s ease-out, opacity 0.18s ease-out";
      if (!cancel && (off > 80 || (fast && off > 24))) {
        el.style.transform = d.axis === "x" ? `translateX(${Math.sign(d.dx) * window.innerWidth}px)` : "translateY(150%)";
        el.style.opacity = "0";
        setTimeout(() => {
          this.$dispatch("toast-dismiss");
          el.style.transition = el.style.transform = el.style.opacity = "";
        }, 180);
        return;
      }
      el.style.transform = "";
      el.style.opacity = "";
      setTimeout(() => (el.style.transition = ""), 180);
      this.$dispatch("toast-release");
    },
  }));

  Alpine.data("chartScrub", () => ({
    timer: null,

    scrub: {
      "@pointerdown"(e) {
        this.track(e);
      },
      "@pointermove"(e) {
        this.track(e);
      },
      "@pointerup"() {
        this.release();
      },
      "@pointercancel"() {
        this.release();
      },
    },

    track(e) {
      if (e.pointerType === "mouse") return;
      clearTimeout(this.timer);
      // A tapped target focused (group-focus) would keep its tooltip too.
      if (this.$root.contains(document.activeElement)) document.activeElement.blur();
      const targets = this.$root.children;
      const r = this.$root.getBoundingClientRect();
      // A grid's cells (data-scrub-cols, row by row) are picked by both axes.
      const cols = Number(this.$root.dataset.scrubCols) || targets.length;
      const rows = Math.ceil(targets.length / cols);
      const clamp = (v, n) => Math.min(Math.max(v, 0), n - 1);
      const col = clamp(Math.floor(((e.clientX - r.left) / r.width) * cols), cols);
      const row = rows > 1 ? clamp(Math.floor(((e.clientY - r.top) / r.height) * rows), rows) : 0;
      this.show(Math.min(row * cols + col, targets.length - 1));
    },

    release() {
      clearTimeout(this.timer);
      this.timer = setTimeout(() => this.show(-1), 1500);
    },

    show(i) {
      [...this.$root.children].forEach((t, k) => t.classList.toggle("is-active", k === i));
    },
  }));
});

// tagDaysChart picks a range of days on a tag's day chart (views.tagDaysChart;
// a category's too, views.categoryDaysChart) and fetches its breakdown: dragging across the bars (mouse or a horizontal
// finger), clicking one (a mouse), shift-clicking to extend the picked days,
// or tapping two bars one after the other. On touch screens the bar under the
// finger shows its tooltip like chartScrub; hoverCat is the category under the
// pointer, highlighted in the tooltip. Clicking away (elsewhere in the
// drawer, its breakdown aside) drops the picked days.
document.addEventListener("alpine:init", () => {
  Alpine.data("tagDaysChart", () => ({
    anchor: -1,
    end: -1,
    dragging: false,
    moved: false,
    tapAnchor: -1,
    hoverCat: "",
    timer: null,

    bars: {
      "@pointerdown"(e) {
        this.down(e);
      },
      "@pointermove"(e) {
        this.move(e);
      },
      "@pointerup"(e) {
        this.up(e);
      },
      "@pointercancel"() {
        this.cancel();
      },
      "@pointerleave"(e) {
        if (e.pointerType === "mouse" && !this.dragging) this.hoverCat = "";
      },
    },

    cols() {
      return [...this.$refs.bars.children];
    },

    colAt(e) {
      const n = this.cols().length;
      const r = this.$refs.bars.getBoundingClientRect();
      return Math.min(Math.max(Math.floor(((e.clientX - r.left) / r.width) * n), 0), n - 1);
    },

    catAt(e) {
      const el = document.elementFromPoint(e.clientX, e.clientY);
      this.hoverCat = el?.closest("[data-cat]")?.dataset.cat ?? "";
    },

    selected() {
      const cols = this.cols();
      const first = cols.findIndex((c) => c.hasAttribute("data-selected"));
      if (first < 0) return null;
      return [first, cols.findLastIndex((c) => c.hasAttribute("data-selected"))];
    },

    down(e) {
      if (e.button > 0) return;
      const i = this.colAt(e);
      this.dragging = true;
      this.moved = false;
      this.anchor = i;
      // Shift extends the picked days from their far end.
      const sel = e.shiftKey && this.selected();
      if (sel) this.anchor = Math.abs(i - sel[0]) > Math.abs(i - sel[1]) ? sel[0] : sel[1];
      this.end = i;
      try {
        this.$refs.bars.setPointerCapture(e.pointerId);
      } catch {}
      if (e.pointerType !== "mouse") {
        clearTimeout(this.timer);
        this.show(i);
      }
      this.catAt(e);
    },

    move(e) {
      this.catAt(e);
      if (!this.dragging) return;
      const i = this.colAt(e);
      if (e.pointerType !== "mouse") this.show(i);
      if (i === this.end) return;
      this.end = i;
      this.moved = true;
      this.paint(this.anchor, this.end);
    },

    up(e) {
      if (!this.dragging) return;
      this.dragging = false;
      const touch = e.pointerType !== "mouse";
      if (touch) this.release();
      if (touch && !this.moved) {
        // A tap shows its day; tapping another bar next picks the days
        // between, tapping the same one again picks it alone.
        const i = this.anchor;
        if (this.tapAnchor >= 0) {
          const a = this.tapAnchor;
          this.tapAnchor = -1;
          this.pick(a, i);
        } else {
          this.tapAnchor = i;
          this.paint(i, i);
        }
        return;
      }
      this.tapAnchor = -1;
      this.pick(this.anchor, this.end);
    },

    cancel() {
      this.dragging = false;
      this.release();
    },

    release() {
      clearTimeout(this.timer);
      this.timer = setTimeout(() => this.show(-1), 1500);
    },

    show(i) {
      this.cols().forEach((c, k) => c.classList.toggle("is-active", k === i));
    },

    paint(a, b) {
      const [lo, hi] = [Math.min(a, b), Math.max(a, b)];
      this.$root.toggleAttribute("data-has-selection", true);
      this.cols().forEach((c, k) => c.toggleAttribute("data-selected", k >= lo && k <= hi));
    },

    away(e) {
      // Not the section's own controls (the breakdown, the month), nor a
      // click closing the drawer, nor one loading the section itself (a
      // category's month bars): its answer replaces the selection, and a
      // second request swapping the same section would find it detached.
      const target = this.$root.dataset.target;
      if (e.target.closest(target) || e.target.closest(`[hx-target="${target}"]`) || !e.target.closest(".drawer-sheet")) return;
      this.tapAnchor = -1;
      if (this.$root.hasAttribute("data-picked")) {
        htmx.ajax("GET", this.$root.dataset.url, { target: this.$root.dataset.target, swap: "outerHTML" });
        return;
      }
      this.$root.removeAttribute("data-has-selection");
      this.cols().forEach((c) => c.removeAttribute("data-selected"));
    },

    pick(a, b) {
      const cols = this.cols();
      const [lo, hi] = [Math.min(a, b), Math.max(a, b)];
      this.paint(lo, hi);
      const from = cols[lo].dataset.day;
      const to = cols[hi].dataset.day;
      const url = `${this.$root.dataset.url}&from=${from}&to=${to}`;
      htmx.ajax("GET", url, { target: this.$root.dataset.target, swap: "outerHTML" });
    },
  }));
});

// balanceFix backs a balance typed as the bank shows it (views.balanceStep):
// the amount input's mask (signed, prefixed with the symbol, the metal
// unit's digits) and its difference with the current one. cur is in troy
// ounces for metals.
document.addEventListener("alpine:init", () => {
  Alpine.data("balanceFix", (id, cur, sym, unit = "") => ({
    id,
    cur,
    sym,
    unit,

    init() {
      if (this.changes) {
        this.$watch("unit", () => this.track());
        this.$el.addEventListener("input", () => this.track());
      }
    },

    // track tells the stepper (fixBalances) around it this one's change.
    track() {
      this.changes[this.id] = this.diff() === 0 ? "" : this.fmtDiff();
    },

    digits() {
      return this.unit === "oz" ? 4 : 2;
    },

    mask(input, money) {
      const prefix = this.sym + " ";
      const s = input.startsWith(prefix) ? input.slice(prefix.length) : input;
      return prefix + money(s.trimStart(), ".", ",", this.digits());
    },

    remask() {
      this.$nextTick(() => {
        const i = this.$root.querySelector("input[inputmode=decimal]");
        if (i?.value) i.dispatchEvent(new Event("input", { bubbles: true }));
      });
    },

    typed() {
      const i = this.$root.querySelector("input[inputmode=decimal]");
      const s = (i?.value ?? "").replace(this.sym, "");
      const n = parseFloat(s.replace(/[^0-9.]/g, ""));
      if (isNaN(n)) return null;
      return /-|−/.test(s) ? -n : n;
    },

    diff() {
      const n = this.typed();
      if (n === null) return 0;
      const cur = this.unit === "g" ? this.cur * 31.1034768 : this.cur;
      const pow = 10 ** this.digits();
      return Math.round((n - cur) * pow) / pow;
    },

    fmtDiff() {
      const d = this.diff();
      const digits = this.digits();
      return (d > 0 ? "+" : "−") + Math.abs(d).toLocaleString(undefined, { minimumFractionDigits: digits, maximumFractionDigits: digits });
    },

    up() {
      return this.diff() > 0;
    },
  }));

  // fixBalances steps through the accounts of the fix balances drawer one at
  // a time (views.FixBalancesForm), the list under it showing every change
  // (balanceFix fills changes) and jumping to one.
  Alpine.data("fixBalances", (n) => ({
    k: 0,
    n,
    changes: {},

    changed() {
      return Object.values(this.changes).filter(Boolean).length;
    },

    go(k) {
      this.k = Math.max(0, Math.min(this.n - 1, k));
      this.$nextTick(() => {
        const i = this.$root.querySelector(`[data-step="${this.k}"] input[inputmode=decimal]`);
        i?.focus();
        i?.select();
      });
    },

    // onEnter goes to the next account, submitting on the last one.
    onEnter(e) {
      if (this.k < this.n - 1) {
        e.preventDefault();
        this.go(this.k + 1);
      }
    },
  }));
});

// recapBanner is the dashboard's offer of the last month's recap, hidden
// once dismissed for that month (YYYY-MM) in this browser.
document.addEventListener("alpine:init", () => {
  Alpine.data("recapBanner", (month) => ({
    shown: true,

    init() {
      try {
        this.shown = localStorage.getItem("recapDismissed") !== month;
      } catch {}
    },

    dismiss() {
      this.shown = false;
      try {
        localStorage.setItem("recapDismissed", month);
      } catch {}
    },
  }));
});

// visaReload re-renders the visa readiness tool after the user's visa
// requirements changed (visa-rules-changed): picking the saved ones, or
// dropping the deleted ones.
function visaReload(detail = {}) {
  const f = document.getElementById("visa-form");
  if (!f) return;
  const params = new URLSearchParams(new FormData(f));
  if (detail.id) {
    params.set("visa", detail.id);
    if (detail.country) params.set("country", detail.country);
  }
  htmx.ajax("GET", "/tools/visa/body?" + params.toString(), { target: "#visa-body", swap: "innerHTML" });
}

// salaryReload re-renders the salary calculator after the user's tax rules
// changed (salary-rules-changed): picking the saved ones, or dropping the
// deleted ones.
function salaryReload(detail = {}) {
  const f = document.getElementById("salary-form");
  if (!f) return;
  const params = new URLSearchParams(new FormData(f));
  const rules = params.get("rules") || "";
  if (detail.id) {
    params.set("rules", detail.id);
    if (detail.country) params.set("country", detail.country);
  } else if (rules !== "builtin" && rules !== "ai") {
    params.delete("rules");
  }
  htmx.ajax("GET", "/tools/salary/body?" + params.toString(), { target: "#salary-body", swap: "innerHTML" });
}

// personOwed is a person's "Owes you" receipt (person_owed.templ): whether
// lent money counts (per browser), copying or sharing it as text.
document.addEventListener("alpine:init", () => {
  Alpine.data("personOwed", () => ({
    debt: false,
    copied: false,
    canShare: typeof navigator.share === "function",

    init() {
      try {
        this.debt = localStorage.getItem("cpOwedDebt") === "1";
      } catch {}
      this.$watch("debt", (on) => {
        try {
          localStorage.setItem("cpOwedDebt", on ? "1" : "0");
        } catch {}
      });
    },

    text() {
      const el = this.$root.querySelector(this.debt ? "[data-owed-text-debt]" : "[data-owed-text]");
      return el ? el.textContent : "";
    },

    async copy() {
      try {
        await navigator.clipboard.writeText(this.text());
        this.copied = true;
        setTimeout(() => (this.copied = false), 1500);
      } catch {}
    },

    async share() {
      try {
        await navigator.share({ text: this.text() });
      } catch (err) {
        if (err && err.name !== "AbortError") this.copy();
      }
    },
  }));
});

// toast is the app's passing message (components.Toast): lines shown for a
// few seconds, from an HX-Trigger "toast" {lines} or show(lines).
document.addEventListener("alpine:init", () => {
  Alpine.store("toast", {
    lines: [],
    // error shows it as a refusal (an error icon).
    error: false,
    timer: null,

    show(lines, error = false) {
      clearTimeout(this.timer);
      this.error = !!error;
      this.lines = Array.isArray(lines) ? lines : [String(lines)];
      this.timer = setTimeout(() => this.dismiss(), 6000);
    },

    dismiss() {
      clearTimeout(this.timer);
      this.lines = [];
    },

    // hold keeps it while it's being swiped, release gives it its time back.
    hold() {
      clearTimeout(this.timer);
    },
    release() {
      if (this.lines.length) this.timer = setTimeout(() => this.dismiss(), 4000);
    },
  });

  document.addEventListener("toast", (ev) => {
    const lines = ev.detail?.lines;
    if (lines?.length) Alpine.store("toast").show(lines, ev.detail?.level === "error");
  });
});
