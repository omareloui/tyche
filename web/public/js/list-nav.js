// List pages' keyboard shortcuts and selection, shared by the transactions
// page (transactions.js extends them) and the other lists (counterparties,
// categories, items, tags, recurrent txs, goals):
//
// - makeListSel: the rows selected to edit or delete together (a store).
// - makeListDeletes: deletes waiting out their undo delay (a store).
// - listNav: a page's keys (vim like moves, counts, sequences, visual
//   selection, operators on groups, jump list…), mixed into its Alpine data.
// - holding a row on touch selects it, dragging on selects more.
//
// Markup (components.SelRowAttrs, ListRowAttrs, SelTile, SelectionBar,
// UndoToast, ShortcutsDialog): a row's wrapper [data-sel-ids] (its id, its
// entities' ids, data-label) holds its focusable row [data-list-row]; groups
// a page can go between and act on carry their own selector (e.g.
// [data-list-section]).

const LIST_UNDO_MS = 5000;
// LIST_HOLD_MS is how long holding a row (touch) takes to select it.
const LIST_HOLD_MS = 450;
// A count or a sequence's first key waits LIST_SEQ_MS for the next; an
// operator falling back to its own action (r, a) LIST_OP_MS for an object.
const LIST_SEQ_MS = 1000;
const LIST_OP_MS = 500;
const LIST_JUMPS_MAX = 100;
const LIST_SETTLE_MS = 150;
const LIST_MODIFIER_KEYS = new Set(["Shift", "Control", "Alt", "Meta", "CapsLock", "AltGraph"]);
// Keys typed in these are theirs.
const LIST_INPUTS = "input, textarea, select, [contenteditable], form, [role=listbox], [role=menu]";
// LIST_DRAG_EDGE is how close (px) to the list's visible edges (under the
// header, above the selection bar) a drag selecting rows scrolls the page,
// faster the closer, up to LIST_DRAG_SPEED px a frame.
const LIST_DRAG_EDGE = 80;
const LIST_DRAG_SPEED = 18;

// listReqSeq tells the requests sent apart, for their answers.
let listReqSeq = 0;

// listRowIds are the entities of a row (its wrapper, [data-sel-ids]): one,
// or more (both legs of a transfer pair).
function listRowIds(el) {
  return (el?.dataset.selIds ?? el?.dataset.id ?? "").split(" ").filter(Boolean);
}

// listSend sends a request whose answer doesn't go to a row (into the
// selection bar's sink), resolving to whether it went through and the
// error message.
function listSend(verb, url, values) {
  const key = String(++listReqSeq);
  return new Promise((resolve) => {
    const done = (e) => {
      if (e.detail.requestConfig?.headers?.["X-List-Req"] !== key) return;
      document.removeEventListener("htmx:afterRequest", done);
      const xhr = e.detail.xhr;
      const ok = !!xhr && xhr.status > 0 && xhr.status < 400;
      resolve({ ok, error: ok ? "" : xhr?.responseText?.trim() || "Something went wrong, try again." });
    };
    document.addEventListener("htmx:afterRequest", done);
    htmx.ajax(verb, url, { target: "#sel-sink", swap: "innerHTML", values, headers: { "X-List-Req": key } });
  });
}

// listShown tells if a row shows: not in a hidden parent, nor in a folded
// details, whose content browsers may only hide with content-visibility (so
// it still has an offsetParent). A folded details' summary shows.
function listShown(el) {
  if (!el || el.offsetParent === null) return false;
  const folded = el.closest("details:not([open])");
  return !folded || el.closest("summary")?.parentElement === folded;
}

// listReachable tells if a row shows, or would once the details folding it
// opens (nothing else hiding it).
function listReachable(el) {
  if (listShown(el)) return true;
  const folded = el?.closest("details:not([open])");
  if (!folded || folded.offsetParent === null) return false;
  for (let n = el; n && n !== folded; n = n.parentElement) {
    if (getComputedStyle(n).display === "none") return false;
  }
  return true;
}

// listFocus focuses a row, unfolding the details it's in.
function listFocus(el) {
  for (let d = el.closest("details:not([open])"); d; d = d.parentElement?.closest("details:not([open])")) {
    d.open = true;
  }
  el.focus({ preventScroll: true });
  el.scrollIntoView({ block: "center", behavior: "smooth" });
}

// listWaitFor resolves with the element sel matches once it's there and
// settled (htmx processed it, the drawer done focusing its own), null after
// a couple of seconds.
function listWaitFor(sel, ms = 2000) {
  const end = Date.now() + ms;
  return new Promise((resolve) => {
    const look = () => {
      const el = document.querySelector(sel);
      if (el) setTimeout(() => resolve(el.isConnected ? el : document.querySelector(sel)), LIST_SETTLE_MS);
      else if (Date.now() > end) resolve(null);
      else requestAnimationFrame(look);
    };
    look();
  });
}

// listNeighbor is the shown stop after the one of el, else the one before,
// to give the focus to when el's goes.
function listNeighbor(el, stops = "[data-list-row]") {
  const rows = [...document.querySelectorAll(stops)].filter(listShown);
  const i = rows.indexOf(el?.closest?.(stops));
  if (i === -1) return null;
  return rows[i + 1] ?? rows[i - 1] ?? null;
}

// listRowStop is a row wrapper's own focusable row, not a nested one's.
function listRowStop(wrap, stops = "[data-list-row]") {
  if (!wrap) return null;
  if (wrap.matches(stops)) return wrap;
  return [...wrap.querySelectorAll(stops)].find((s) => s.closest("[data-sel-ids]") === wrap) ?? null;
}

// listByPosition sorts elements as they read on screen (top to bottom, then
// left to right), not as they are in the DOM: lists sort their cards with
// CSS order (items, counterparties, categories). by maps an element to the
// one measured.
function listByPosition(els, by = (el) => el) {
  const at = new Map(els.map((el) => [el, by(el)?.getBoundingClientRect()]));
  return els.toSorted((a, b) => {
    const ra = at.get(a);
    const rb = at.get(b);
    if (!ra || !rb) return 0;
    return Math.abs(ra.top - rb.top) > 1 ? ra.top - rb.top : ra.left - rb.left;
  });
}

// listStickyHeight is how much of the top of the screen the sticky nav
// covers (plus extra, e.g. the transactions' month header).
function listStickyHeight(extra = 0) {
  const rem = parseFloat(getComputedStyle(document.documentElement).fontSize) || 16;
  return 4 * rem + extra;
}

// activeListSel is the selection store of the page shown: the one whose
// list is in the page.
function activeListSel() {
  const A = window.Alpine;
  if (!A) return null;
  for (const name of ["txSel", "listSel"]) {
    const s = A.store(name);
    if (s?.cfg?.root && document.querySelector(s.cfg.root)) return s;
  }
  return null;
}

// makeListSel is a selection store: some rows (by their wrapper's id,
// [data-sel-ids]), or all of what a filter matches when the page says so
// (cfg.allValues). Rows show it as data-selected (paint), kept across the
// list's re-renders. cfg:
//   root      the list's selector
//   noun      [one, many], e.g. ["item", "items"]
//   dels      the deletes store's name (makeListDeletes)
//   editURL   POSTed the selection, answering the bulk edit drawer (#drawer)
//   pickURL   POSTed the selection + "/<field>", answering the bar's picker
//   canEdit   false: no Edit (e: nothing)
//   total     () => how many the filter matches (else the rows loaded)
//   hasMore   () => whether rows are left to load
//   allValues (total) => the values sending all of the filter's
//   busy      POST paths showing the selected rows busy while sent
//   deletable the rows remove takes (default [data-deletable])
function makeListSel(cfg = {}) {
  return {
    cfg,
    on: false,
    // sel maps the selected rows' element ids to their entities' ids.
    sel: {},
    all: false,
    // total is how many rows the filter matches, loaded how many (top
    // level, reachable) rows are; both read from the list (refresh).
    total: 0,
    loaded: 0,
    // last is the row toggled last, where a shift-click range starts.
    last: null,
    // visual is the row visual mode (v) started on, the rows from it to the
    // focused one selected on top of base, the ones selected before.
    visual: null,
    base: {},
    notice: "",
    noticeTimer: null,
    // picking is the field picked for them all from the bar (#sel-pick),
    // "" when none is open.
    picking: "",

    // setup points the store at a page's list (the shared listSel, a page
    // at a time).
    setup(cfg) {
      this.clear();
      this.notice = "";
      this.cfg = cfg;
    },

    get count() {
      return this.all ? this.total : Object.keys(this.sel).length;
    },

    clear() {
      this.closePick();
      this.on = false;
      this.sel = {};
      this.all = false;
      this.last = null;
      this.visual = null;
      this.paint();
    },

    noun(n) {
      const [one, many] = this.cfg.noun ?? ["row", "rows"];
      return n === 1 ? one : many;
    },

    // startVisual selects from el on, as the focus moves (extendTo).
    startVisual(el) {
      if (!el?.id) return;
      if (this.all) {
        this.all = false;
        this.selectLoaded();
      }
      this.on = true;
      this.visual = el.id;
      this.base = { ...this.sel };
      this.extendTo(el);
    },

    // extendTo selects the rows from where visual mode started to el.
    extendTo(el) {
      if (!this.visual || !el?.id) return;
      const rows = this.shownRows();
      const from = rows.findIndex((r) => r.id === this.visual);
      const to = rows.indexOf(el);
      if (from === -1 || to === -1) return;
      this.sel = { ...this.base };
      for (const r of rows.slice(Math.min(from, to), Math.max(from, to) + 1)) this.sel[r.id] = listRowIds(r);
      this.last = el.id;
      this.refresh();
    },

    // rows are the selectable rows loaded, nested ones (e.g. transfer
    // sides) included; top only the list's own.
    rows(top = false) {
      if (!this.cfg.root) return [];
      const hidden = this.cfg.dels ? Alpine.store(this.cfg.dels)?.hidden : null;
      const sel = `${this.cfg.root} ${top ? "[data-sel-top]" : "[data-sel-ids]"}`;
      return [...document.querySelectorAll(sel)].filter((el) => !hidden?.has(el.id));
    },

    // shownRows are the rows showing, the ones a range goes over.
    shownRows() {
      return listByPosition(
        this.rows().filter((r) => listShown(listRowStop(r))),
        (r) => listRowStop(r),
      );
    },

    // selectable are the top rows "select all" takes: the ones a filter
    // hides left out, the ones folded in a details in.
    selectable() {
      return this.rows(true).filter((r) => listReachable(listRowStop(r) ?? r));
    },

    // toggle selects or unselects a row; range selects the rows from the one
    // toggled last to it.
    toggle(el, range = false) {
      if (!el?.id) return;
      this.on = true;
      if (this.all) {
        // Unselecting one of all: the loaded ones less it.
        this.all = false;
        this.selectLoaded();
      }
      const rows = this.shownRows();
      const from = range && this.last ? rows.findIndex((r) => r.id === this.last) : -1;
      const to = rows.indexOf(el);
      if (from !== -1 && to !== -1) {
        for (const r of rows.slice(Math.min(from, to), Math.max(from, to) + 1)) this.sel[r.id] = listRowIds(r);
      } else if (this.sel[el.id]) {
        delete this.sel[el.id];
      } else {
        this.sel[el.id] = listRowIds(el);
      }
      this.last = el.id;
      this.refresh();
    },

    selectLoaded() {
      for (const r of this.selectable()) this.sel[r.id] = listRowIds(r);
      this.refresh();
    },

    hasMore() {
      return !!this.cfg.hasMore?.();
    },

    // canSelectMore offers the loaded rows not selected yet, then all of the
    // filter's when there are more to load.
    canSelectMore() {
      if (this.all) return false;
      return this.count < this.loaded || (this.hasMore() && this.total > this.count);
    },

    moreText() {
      if (this.count < this.loaded) return this.hasMore() ? `Select the ${this.loaded} loaded` : `Select all ${this.loaded}`;
      return `Select all ${this.total} matching`;
    },

    selectMore() {
      if (this.count < this.loaded) this.selectLoaded();
      else if (this.cfg.allValues) {
        this.all = true;
        this.paint();
      }
    },

    countText() {
      if (this.all) return `All ${this.total} selected`;
      return this.count ? `${this.count} selected` : `Tap ${this.noun(2)} to select them`;
    },

    // refresh reads the list's counts again and paints the rows.
    refresh() {
      this.loaded = this.selectable().length;
      this.total = this.cfg.total?.() ?? this.loaded;
      this.paint();
    },

    paint() {
      if (!this.cfg.root) return;
      for (const el of document.querySelectorAll(`${this.cfg.root} [data-sel-ids]`)) {
        const on = this.on && (!!this.sel[el.id] || (this.all && el.hasAttribute("data-sel-top")));
        el.toggleAttribute("data-selected", on);
      }
    },

    values() {
      if (this.all && this.cfg.allValues) return this.cfg.allValues(this.total);
      return { id: [...new Set(Object.values(this.sel).flat())] };
    },

    // edit opens the bulk edit drawer, which first drops the rows that can't
    // be edited (sel-drop).
    edit() {
      if (!this.count || !this.cfg.editURL) return;
      htmx.ajax("POST", this.cfg.editURL, { target: "#drawer", swap: "innerHTML", values: this.values() });
    },

    // pick opens the bar's picker of field setting it on them all at once,
    // which first drops the rows that can't take it (sel-drop), opening
    // nothing when none can.
    async pick(field) {
      if (!this.count || !this.cfg.pickURL) return;
      this.picking = field;
      await htmx.ajax("POST", `${this.cfg.pickURL}/${field}`, {
        target: "#sel-pick",
        swap: "innerHTML",
        values: this.values(),
      });
      if (this.picking === field && !document.querySelector("#sel-pick [data-bulk-pick]")) this.closePick();
    },

    closePick() {
      this.picking = "";
      const slot = document.getElementById("sel-pick");
      if (slot) slot.innerHTML = "";
    },

    // send posts the selection (plus values) to url, e.g. a bar's action
    // (archive them all), telling its error in the bar.
    async send(url, values = {}) {
      if (!this.count) return false;
      const { ok, error } = await listSend("POST", url, { ...this.values(), ...values });
      if (!ok) this.notify(error);
      return ok;
    },

    // selectRows selects rows (a group's: vis, vid…), in place of what
    // visual mode had selected from where it started, ending it.
    selectRows(els) {
      if (!els.length) return;
      if (this.all) {
        this.all = false;
        this.selectLoaded();
      }
      this.on = true;
      if (this.visual) {
        this.sel = { ...this.base };
        this.visual = null;
      }
      for (const r of els) this.sel[r.id] = listRowIds(r);
      this.last = els.at(-1).id;
      this.refresh();
    },

    // drop unselects the rows holding any of ids (e.g. the ones that can't
    // be edited); all of the filter's stay so, the server leaving them out.
    drop(ids) {
      if (this.all || !ids?.length) return;
      const out = new Set(ids);
      for (const [key, rowIds] of Object.entries(this.sel)) {
        if (rowIds.some((id) => out.has(id))) delete this.sel[key];
      }
      this.paint();
    },

    // remove deletes the selected rows with an undo (cfg.dels).
    async remove() {
      if (!this.count || !this.cfg.dels) return;
      const all = Object.keys(this.sel)
        .map((id) => document.getElementById(id))
        .filter(Boolean);
      const els = all.filter((el) => el.matches(this.cfg.deletable ?? "[data-deletable]"));
      this.clear();
      Alpine.store(this.cfg.dels).removeMany(els);
      const kept = all.length - els.length;
      if (kept) this.notify(`${kept} ${this.noun(kept)} can't be deleted from here, left out`);
    },

    // markBusy shows the rows a bulk request acts on busy (main.css's busy
    // rows) until it's answered, as it isn't sent from them: the selected
    // ones, or the loaded ones when all of the filter's are.
    markBusy(xhr) {
      const rows = this.all ? this.rows(true) : this.rows().filter((r) => this.sel[r.id]);
      for (const r of rows) r.classList.add("htmx-request");
      xhr.addEventListener("loadend", () => {
        for (const r of rows) r.classList.remove("htmx-request");
      });
    },

    notify(text) {
      this.notice = text;
      clearTimeout(this.noticeTimer);
      this.noticeTimer = setTimeout(() => (this.notice = ""), 5000);
    },
  };
}

// makeListDeletes holds the deletes waiting out their undo delay, all sent
// at once when it ends (each delete restarts it), or undone together. Their
// rows stay in the DOM, hidden by a stylesheet out of the swapped list, so
// undoing is instant and the list re-rendering never shows them back. cfg:
//   url     POSTed the ids (id=…) to delete
//   target  where its answer goes (outerHTML), else nowhere (swap none:
//           out of band swaps and HX-Trigger only)
//   noun    [one, many]
//   stops   the rows' focusable stops
//   styleID the hiding stylesheet's id
function makeListDeletes(cfg = {}) {
  return {
    cfg,
    // pending is the deletes the toast offers to undo, as {ids, el, label}:
    // the row's entities and its element's id.
    pending: [],
    timer: null,
    // toast is the shown toast: its text, and a key restarting its countdown.
    toast: null,
    // left is the seconds left before the pending deletes are sent.
    left: 0,
    deadline: 0,
    ticker: null,
    // hidden is every row hidden, by element id: pending ones and sent ones
    // (gone from the list once answered; shown again if the delete fails).
    hidden: new Set(),

    // setup points the store at a page's list, sending what the last one
    // had pending.
    setup(cfg) {
      if (cfg.url !== this.cfg.url) this.flush();
      this.cfg = cfg;
    },

    remove(el) {
      this.removeMany([el]);
    },

    // removeMany deletes rows (their wrappers) with one undo.
    removeMany(els) {
      const rows = els.filter((el) => el?.id && listRowIds(el).length && !this.hidden.has(el.id));
      if (!rows.length || !this.cfg.url) return;
      // The focus in a row (e.g. its menu's Delete) goes on to the next
      // row, as deleting with the key does, rather than to the page.
      const stops = this.cfg.stops ?? "[data-list-row]";
      const focused = rows.find((el) => el.contains(document.activeElement));
      if (focused) listNeighbor(listRowStop(focused, stops), stops)?.focus({ preventScroll: true });
      for (const el of rows) this.pending.push({ ids: listRowIds(el), el: el.id, label: el.dataset.label });
      this.hide(rows.map((el) => el.id));
      clearTimeout(this.timer);
      this.timer = setTimeout(() => this.commit(), LIST_UNDO_MS);
      this.countDown();
      const n = this.pending.length;
      const [, many] = this.cfg.noun ?? ["row", "rows"];
      this.toast = {
        text: n === 1 && this.pending[0].label ? `Deleted “${this.pending[0].label}”` : `Deleted ${n} ${n === 1 ? this.cfg.noun?.[0] ?? "row" : many}`,
        key: (this.toast?.key ?? 0) + 1,
      };
    },

    // countDown (re)starts the seconds the toast shows.
    countDown() {
      this.deadline = Date.now() + LIST_UNDO_MS;
      const tick = () => (this.left = Math.max(0, Math.ceil((this.deadline - Date.now()) / 1000)));
      tick();
      this.ticker ??= setInterval(tick, 200);
    },

    stopCountDown() {
      clearInterval(this.ticker);
      this.ticker = null;
    },

    undo() {
      clearTimeout(this.timer);
      this.stopCountDown();
      this.show(this.pending.map((p) => p.el));
      this.pending = [];
      this.toast = null;
    },

    commit() {
      clearTimeout(this.timer);
      this.stopCountDown();
      const ids = this.pending.flatMap((p) => p.ids);
      const els = this.pending.map((p) => p.el);
      this.pending = [];
      this.toast = null;
      if (!ids.length) return;
      // Shown back if it fails (htmx shows the error).
      const key = String(++listReqSeq);
      const done = (e) => {
        if (e.detail.requestConfig?.headers?.["X-List-Delete"] !== key) return;
        document.removeEventListener("htmx:afterRequest", done);
        if (!e.detail.successful) this.show(els);
      };
      document.addEventListener("htmx:afterRequest", done);
      const target = this.cfg.target;
      htmx.ajax("POST", this.cfg.url, {
        target: target ?? "body",
        swap: target ? "outerHTML" : "none",
        values: { id: ids },
        headers: { "X-List-Delete": key },
      });
    },

    // flush sends the pending deletes right away, when leaving the page.
    flush() {
      clearTimeout(this.timer);
      this.stopCountDown();
      if (this.pending.length && this.cfg.url) {
        const body = new URLSearchParams(this.pending.flatMap((p) => p.ids.map((id) => ["id", id])));
        fetch(this.cfg.url, { method: "POST", body, keepalive: true, headers: { "HX-Request": "true" } });
      }
      this.pending = [];
      this.toast = null;
      this.show([...this.hidden]);
    },

    hide(ids) {
      for (const id of ids) this.hidden.add(id);
      this.paint();
    },

    show(ids) {
      for (const id of ids) this.hidden.delete(id);
      this.paint();
    },

    paint() {
      const sid = this.cfg.styleID ?? "list-hidden";
      let style = document.getElementById(sid);
      if (!style) {
        style = document.createElement("style");
        style.id = sid;
        document.head.append(style);
      }
      style.textContent = [...this.hidden].map((id) => `#${CSS.escape(id)}{display:none!important}`).join("");
    },
  };
}

// listNav is a list page's keys, mixed into its Alpine data (spread). cfg:
//   sel        the selection store's name
//   dels       the deletes store's name
//   stops      where j/k move the focus
//   shortcuts  the shortcuts' dialog id (components.ShortcutsDialog)
//   objects    {letter: group selector}: ]x / [x go between them, [op]ix /
//              [op]ax act on one (select, delete; operators more)
//   operators  more operator letters than d, done by navObject
//   prefixes   more keys waiting for the next one than g z ] [
//   sticky     () => extra px of sticky headers on top of the nav
//   openFolded ]x / [x go into a folded group (a details), opening it
//   picks      {key: {field, kind, open}}: while selecting, the bar's pick
//              of field for them all; else the focused one's: the quick
//              pick #pick-<kind>-<field>-<id> of its details (its
//              data-details), or the drawer at its data-<open> url
//   toggles    {key: {url, name, attr}}: posts the focused (or selected)
//              ones to url with name=1, or 0 when they all have attr
//              (archive / unarchive, pause / resume), asking confirm
//              first when turning it on
// The page may define navBlocked() (more drawers its keys stay off for),
// navKey(seq, ctx) (its own keys, before these; undefined = not its,
// false = not done, true = done, "moved" = the focus moved) and
// navObject(op, rows) (its operators on a group's rows).
function listNav(cfg) {
  const ops = "d" + (cfg.operators ?? []).join("");
  const objects = cfg.objects ?? {};
  const keys = Object.keys(objects).join("");
  const objectSeq = keys ? new RegExp(`^([${ops}]?)[ia]([${keys}])$`) : null;
  const opSeq = new RegExp(`^[${ops}]$`);
  const opObjSeq = new RegExp(`^[${ops}][ia]$`);
  const multi = [...Object.keys(cfg.picks ?? {}), ...Object.keys(cfg.toggles ?? {})].filter((k) => k.length > 1);
  const prefixes = new Set(["g", "]", "[", "z", ...(cfg.prefixes ?? []), ...multi.map((k) => k[0])]);
  // An operator not followed by an object does its own thing (r reviews,
  // a archives / quick adds): d waits for dd instead.
  const fallback = new Set(["a", ...(cfg.operators ?? [])]);

  return {
    nav: cfg,
    // pending is the first key of a sequence (gg, ]s, cc…) waiting for the
    // next one, typed at pendingAt; count a count typed before a key (5j),
    // at countAt.
    pending: "",
    pendingAt: 0,
    // pendingTimer runs an operator key waiting for its object on its own
    // when nothing follows (LIST_OP_MS); noWait is the key run so, not
    // waiting again.
    pendingTimer: null,
    noWait: "",
    count: 0,
    countAt: 0,
    // jumps is vim's jump list: the rows (their wrappers' ids) the focus
    // jumped from (gg, G, ]s, H…), oldest first; jumpAt where Ctrl+o /
    // Ctrl+i are in it (jumps.length = past the newest).
    jumps: [],
    jumpAt: 0,

    navSel() {
      return Alpine.store(this.nav.sel);
    },

    navDels() {
      return this.nav.dels ? Alpine.store(this.nav.dels) : null;
    },

    // navOff tells the keys stay off: a drawer or the create form open, the
    // page hidden (e.g. another tab's).
    navOff() {
      if (this.openCreateForm || document.querySelector("#drawer [data-drawer]")) return true;
      if (this.$root.offsetParent === null) return true;
      return !!this.navBlocked?.();
    },

    // onSelectClick, before anything in the row gets the click: while
    // selecting, a click anywhere on a row toggles it; out of it, on a row's
    // tile turned check (SelTile) starts selecting.
    onSelectClick(e) {
      const sel = this.navSel();
      const box = e.target.closest?.("[data-sel-box]");
      const row = e.target.closest?.("[data-list-row]");
      if (!row || (!sel.on && !box)) return;
      // A menu opened before selecting still works.
      if (!box && e.target.closest("[role=menu]")) return;
      e.preventDefault();
      e.stopPropagation();
      const wrap = row.closest("[data-sel-ids]");
      // The click ending a hold already selected it.
      if (Date.now() - Number(wrap?.dataset.heldAt ?? 0) < 600) return;
      sel.toggle(wrap, e.shiftKey);
    },

    // toggleShortcuts opens or closes the keyboard shortcuts' dialog.
    toggleShortcuts() {
      const d = document.getElementById(this.nav.shortcuts);
      if (!d) return;
      if (d.open) d.close();
      else d.showModal();
    },

    onKey(e) {
      if (e.metaKey || e.altKey || e.defaultPrevented) return;
      const t = e.target;
      // The shortcuts' dialog takes no other key while open (Escape closes it).
      if (document.getElementById(this.nav.shortcuts)?.open) {
        if (e.key === "?") {
          e.preventDefault();
          this.toggleShortcuts();
        }
        return;
      }
      if (this.navOff()) return;
      const sel = this.navSel();
      if (e.ctrlKey) {
        if (e.shiftKey || t.closest?.(LIST_INPUTS)) return;
        if (e.key === "o" || e.key === "i") {
          // Prevented either way: Ctrl+o would open a file.
          if (this.jump(e.key === "o" ? -1 : 1, t) && sel.visual) sel.extendTo(document.activeElement?.closest?.("[data-sel-ids]"));
        } else if (!this.vimScroll(e.key, t)) return;
        e.preventDefault();
        return;
      }
      if (e.key === "Escape" && sel.on && !t.closest?.("input, textarea, select, [role=listbox], [role=menu]")) {
        e.preventDefault();
        // An open picker of the bar closes first.
        if (sel.picking) sel.closePick();
        else sel.clear();
        return;
      }
      if (e.key === "/" && !t.closest?.("input, textarea, select, [contenteditable]")) {
        // The search opens itself (components.ExpandingSearch).
        if (!this.$root.querySelector("[data-expanding-search]") && !document.querySelector("[data-expanding-search]")) return;
        e.preventDefault();
        window.dispatchEvent(new CustomEvent("search-open"));
        return;
      }
      if (t.closest?.(LIST_INPUTS)) return;
      // Modifiers alone don't end a sequence (shift for G, X…).
      if (LIST_MODIFIER_KEYS.has(e.key)) return;

      const stop = t.closest?.(this.nav.stops);
      const wrap = t.closest?.("[data-sel-ids]");
      const now = Date.now();

      // A count (5j, 3]s) waits for its key a moment.
      if (/^[1-9]$/.test(e.key) || (e.key === "0" && this.count && now - this.countAt < LIST_SEQ_MS)) {
        this.count = now - this.countAt < LIST_SEQ_MS ? Math.min(this.count * 10 + Number(e.key), 999) : Number(e.key);
        this.countAt = now;
        this.pending = "";
        e.preventDefault();
        return;
      }
      // A sequence's first keys wait for the next one a moment.
      const waiting = this.pending && now - this.pendingAt < LIST_SEQ_MS ? this.pending : "";
      clearTimeout(this.pendingTimer);
      this.pending = "";
      let seq = waiting + e.key;
      // An operator not followed by an object (rj) does its own thing first.
      if (fallback.has(waiting) && !this.isPrefix(seq, sel) && !objectSeq?.test(seq)) {
        this.runAlone(waiting, t);
        seq = e.key;
      }
      if (this.noWait !== seq && this.isPrefix(seq, sel)) {
        this.pending = seq;
        this.pendingAt = now;
        if (this.count) this.countAt = now;
        if (fallback.has(seq)) {
          this.pendingTimer = setTimeout(() => {
            if (this.pending !== seq) return;
            this.pending = "";
            this.runAlone(seq, t);
          }, LIST_OP_MS);
        }
        e.preventDefault();
        return;
      }
      // An operator on a group: dis, vid, is / as in visual mode.
      const obj = objectSeq?.exec(seq);
      if (obj && (obj[1] || sel.visual)) {
        this.count = 0;
        if (!this.onObject(obj[1] || "v", objects[obj[2]], t)) return;
        e.preventDefault();
        return;
      }
      const n = this.count && now - this.countAt < LIST_SEQ_MS ? this.count : 1;
      this.count = 0;
      // moves repeats a move n times, from where the focus goes each time.
      const moves = (fn) => {
        for (let i = 0; i < n; i++) if (!fn(document.activeElement)) break;
      };
      const ctx = { e, t, stop, wrap, sel, n, moves };
      let done = this.navKey?.(seq, ctx);
      if (done === undefined) done = this.baseKey(seq, ctx);
      if (!done) return;
      e.preventDefault();
      // Visual mode selects from where it started to the focused row.
      if (done === "moved" && sel.visual) sel.extendTo(document.activeElement?.closest?.("[data-sel-ids]"));
    },

    // baseKey does the keys every list has; see navKey for what it answers.
    baseKey(seq, { e, t, stop, wrap, sel, moves }) {
      const dels = this.navDels();
      const pick = this.nav.picks?.[seq];
      if (pick) return this.pickKey(pick, wrap, stop, sel);
      const toggle = this.nav.toggles?.[seq];
      if (toggle) return this.toggleKey(toggle, wrap, sel);
      if (seq.length === 2 && (seq[0] === "]" || seq[0] === "[") && this.nav.objects?.[seq[1]]) {
        this.markJump(t);
        moves((f) => this.focusGroup(f, seq[0] === "]" ? 1 : -1, this.nav.objects[seq[1]]));
        return "moved";
      }
      switch (seq) {
        case "?":
          this.toggleShortcuts();
          return true;
        case "n":
          if (this.openCreateForm === undefined) return false;
          this.openCreateForm = true;
          return true;
        case "j":
        case "k":
          moves((f) => this.focusRow(f, seq === "j" ? 1 : -1));
          return "moved";
        case "h":
        case "l":
          moves((f) => this.focusSide(f, seq === "l" ? 1 : -1));
          return "moved";
        case "gg":
        case "G":
          this.markJump(t);
          this.focusEdge(seq === "gg");
          return "moved";
        case "H":
        case "M":
        case "L":
          this.markJump(t);
          this.focusInView(seq);
          return "moved";
        case "zz": {
          const el = t.closest?.(this.nav.stops);
          if (!el) return false;
          el.scrollIntoView({ block: "center", behavior: "smooth" });
          return true;
        }
        case "e": {
          if (sel.on && sel.count) {
            if (sel.cfg.canEdit === false) return false;
            sel.edit();
            return true;
          }
          const url = wrap?.dataset.edit ?? stop?.dataset.edit;
          if (!url) return false;
          htmx.ajax("GET", url, { target: "#drawer", swap: "innerHTML" });
          return true;
        }
        case "v":
        case "V":
          if (sel.visual) sel.visual = null;
          else sel.startVisual(wrap);
          return true;
        case "o": {
          // As vim's: the other end of the visual selection, the focused row
          // becoming where it started, the rows selected the same.
          if (!sel.visual) return false;
          const start = document.getElementById(sel.visual);
          const other = listRowStop(start, this.nav.stops);
          if (!wrap?.id || !other) return false;
          sel.visual = wrap.id;
          other.focus({ preventScroll: true });
          other.scrollIntoView({ block: "center", behavior: "smooth" });
          return true;
        }
        case " ":
          // Space only selects while selecting, else it scrolls the page.
          if (!sel.on) return false;
        // falls through
        case "x":
        case "X":
          if (!wrap) return false;
          // Toggling by hand ends visual mode, keeping what it selected.
          sel.visual = null;
          sel.toggle(wrap, e.shiftKey);
          return true;
        case "d":
          // Only reached while selecting (else d waits for dd, dis…).
          if (!sel.on || !sel.count) return false;
          sel.remove();
          return true;
        case "Delete":
        case "Backspace":
          if (sel.on) {
            sel.remove();
            return true;
          }
        // falls through
        case "dd":
          if (!wrap || !dels || !this.canDelete(wrap)) return false;
          this.focusRow(t, 1) || this.focusRow(t, -1);
          dels.remove(wrap);
          return true;
        case "u":
          return this.undoDelete();
        default:
          return false;
      }
    },

    // pickKey sets a field (pick) of the selected ones from the bar, else
    // opens the focused one's pick.
    pickKey(pick, wrap, stop, sel) {
      if (sel.on && sel.count) {
        sel.pick(pick.field);
        return true;
      }
      if (!wrap) return false;
      if (pick.open) {
        const url = wrap.dataset[pick.open];
        if (!url) return false;
        htmx.ajax("GET", url, { target: "#drawer", swap: "innerHTML" });
        return true;
      }
      const url = wrap.dataset.details ?? stop?.dataset.details;
      const id = listRowIds(wrap)[0];
      if (!url || !id) return false;
      this.pickInDetails(url, `#pick-${pick.kind}-${pick.field}-${CSS.escape(id)}`);
      return true;
    },

    // pickInDetails opens the details at url, then clicks its quick pick
    // (views.QuickPick) matching sel.
    async pickInDetails(url, sel) {
      await htmx.ajax("GET", url, { target: "#drawer", swap: "innerHTML" });
      (await listWaitFor(sel))?.click();
    },

    // toggleKey turns a flag (toggle) of the selected ones, else of the
    // focused one, on, or off when they all have it.
    toggleKey(toggle, wrap, sel) {
      const rows = sel.on && sel.count ? sel.rows().filter((r) => sel.sel[r.id]) : wrap ? [wrap] : [];
      if (!rows.length) return false;
      // On the wrapper, or the card between it and its row.
      const has = (r) => r.matches(`[${toggle.attr}]`) || !!listRowStop(r, this.nav.stops)?.closest(`[${toggle.attr}]`);
      const on = rows.every(has);
      const send = () =>
        listSend("POST", toggle.url, { id: rows.flatMap(listRowIds), [toggle.name]: on ? "0" : "1" }).then(
          ({ ok, error }) => ok || sel.notify(error),
        );
      if (!on && toggle.confirm) askConfirm(toggle.confirm).then((ok) => ok && send());
      else send();
      return true;
    },

    // canDelete tells if a row can be deleted (nav.deletable, a goal with
    // money can't from here).
    canDelete(wrap) {
      return wrap.matches(this.nav.deletable ?? "[data-deletable]");
    },

    // undoDelete takes back the deletes the toast offers to undo, focusing
    // the first row back. Reports if there were.
    undoDelete() {
      const dels = this.navDels();
      if (!dels?.toast || !dels.pending.length) return false;
      const first = dels.pending[0].el;
      dels.undo();
      listRowStop(document.getElementById(first), this.nav.stops)?.focus({ preventScroll: true });
      return true;
    },

    // isPrefix reports if seq waits for more keys: a sequence's first, an
    // operator and its i / a, i / a alone in visual mode. While rows are
    // selected operators act on them at once, as vim's visual mode does.
    isPrefix(seq, sel) {
      if (prefixes.has(seq) || (!!sel.visual && objectSeq && /^[ia]$/.test(seq))) return true;
      if (sel.on && sel.count) return false;
      return opSeq.test(seq) || (!!objectSeq && opObjSeq.test(seq));
    },

    // runAlone runs an operator key waiting for its object as if typed on
    // its own (r reviews, a archives).
    runAlone(key, target) {
      this.noWait = key;
      try {
        this.onKey({ key, target, shiftKey: false, ctrlKey: false, metaKey: false, altKey: false, preventDefault() {} });
      } finally {
        this.noWait = "";
      }
    },

    // onObject does op on the rows of the group holding from: selects them
    // (v), deletes them with one undo (d), or the page's operators
    // (navObject). Reports if it did.
    onObject(op, groups, from) {
      const group = from?.closest?.(groups);
      if (!group || !this.$root.contains(group)) return false;
      const sel = this.navSel();
      const rows = sel.rows(true).filter((r) => group.contains(r));
      if (!rows.length) return false;
      switch (op) {
        case "v":
          sel.selectRows(rows);
          return true;
        case "d": {
          const dels = this.navDels();
          if (!dels) return false;
          // The focus goes on past the group, its rows all going.
          const stops = [...this.$root.querySelectorAll(this.nav.stops)].filter((s) => listShown(s) && !group.contains(s));
          const next =
            stops.find((s) => group.compareDocumentPosition(s) & Node.DOCUMENT_POSITION_FOLLOWING) ??
            stops.findLast((s) => group.compareDocumentPosition(s) & Node.DOCUMENT_POSITION_PRECEDING);
          dels.removeMany(rows.filter((r) => this.canDelete(r)));
          next?.focus({ preventScroll: true });
          return true;
        }
        default:
          return !!this.navObject?.(op, rows);
      }
    },

    // jumpKey is what the jump list keeps of the row holding el: its
    // wrapper's id, as the list's rows get swapped.
    jumpKey(el) {
      const stop = el?.closest?.(this.nav.stops);
      if (!stop || !this.$root.contains(stop)) return null;
      return stop.closest("[id]")?.id ?? null;
    },

    // jumpStop is the row a jump list key stands for, null once gone.
    jumpStop(key) {
      const wrap = document.getElementById(key);
      if (!wrap || !this.$root.contains(wrap)) return null;
      if (wrap.matches(this.nav.stops)) return wrap;
      return [...wrap.querySelectorAll(this.nav.stops)].find((s) => s.closest("[id]") === wrap) ?? null;
    },

    // markJump records the row the focus is about to jump from, as vim
    // does: once (an older entry of it dropped), as the newest, Ctrl+o
    // going back from there.
    markJump(from) {
      const key = this.jumpKey(from);
      if (!key) return;
      this.jumps = this.jumps.filter((k) => k !== key);
      this.jumps.push(key);
      if (this.jumps.length > LIST_JUMPS_MAX) this.jumps.shift();
      this.jumpAt = this.jumps.length;
    },

    // jump goes back (Ctrl+o, step -1) or forward again (Ctrl+i, 1) in the
    // jump list, skipping (and dropping) the rows no longer in the list.
    // Going back from the newest keeps where the focus is first, for Ctrl+i
    // to come back to.
    jump(step, from) {
      if (step < 0 && this.jumpAt >= this.jumps.length) {
        const key = this.jumpKey(from);
        if (key) {
          this.jumps = this.jumps.filter((k) => k !== key);
          this.jumps.push(key);
          this.jumpAt = this.jumps.length - 1;
        }
      }
      const cur = this.jumpKey(from);
      for (let i = this.jumpAt + step; i >= 0 && i < this.jumps.length; i += step) {
        const key = this.jumps[i];
        if (key === cur) continue;
        const stop = this.jumpStop(key);
        if (!stop || !listReachable(stop)) {
          this.jumps.splice(i, 1);
          if (step > 0) i--;
          continue;
        }
        this.jumpAt = i;
        listFocus(stop);
        return true;
      }
      return false;
    },

    stickyHeight() {
      return listStickyHeight(this.nav.sticky?.() ?? 0);
    },

    // vimScroll scrolls the page as vim does for Ctrl+key: e/y a row, d/u
    // half a screen, f/b a screen (less the sticky headers, so no row is
    // skipped). A focused row scrolled out of view hands the focus on to the
    // nearest one in view. Reports if key is one of them.
    vimScroll(key, from) {
      const sticky = this.stickyHeight();
      const page = window.innerHeight - sticky;
      const steps = { e: 64, y: -64, d: page / 2, u: -page / 2, f: page, b: -page };
      const by = steps[key];
      if (by === undefined) return false;
      window.scrollBy({ top: by, behavior: key === "e" || key === "y" ? "instant" : "smooth" });

      const cur = from.closest?.(this.nav.stops);
      if (!cur || !this.$root.contains(cur)) return true;
      // Where the page ends up once scrolled (a smooth scroll is still going).
      const top = Math.max(0, Math.min(window.scrollY + by, document.documentElement.scrollHeight - window.innerHeight));
      const shift = top - window.scrollY;
      const inView = (el) => {
        const r = el.getBoundingClientRect();
        return r.top - shift >= sticky && r.bottom - shift <= window.innerHeight;
      };
      if (inView(cur)) return true;
      const rows = this.navStops().filter(inView);
      const next = by > 0 ? rows[0] : rows.at(-1);
      next?.focus({ preventScroll: true });
      return true;
    },

    // navStops are the shown stops.
    navStops() {
      return listByPosition([...this.$root.querySelectorAll(this.nav.stops)].filter(listShown));
    },

    // stopsFrom is the index in stops to go on from, step away: the one
    // holding from, else the nearest one in the direction (off the rows,
    // e.g. a section's header), else before the first / after the last.
    stopsFrom(from, step, stops) {
      const i = stops.indexOf(from?.closest?.(this.nav.stops));
      if (i !== -1) return i;
      if (from instanceof Node && this.$root.contains(from) && from !== this.$root) {
        const after = stops.findIndex((r) => from.compareDocumentPosition(r) & Node.DOCUMENT_POSITION_FOLLOWING);
        return step > 0 ? (after === -1 ? stops.length : after) - 1 : after === -1 ? stops.length : after;
      }
      return step > 0 ? -1 : stops.length;
    },

    // focusMatch moves the focus to the next (step 1) or previous (-1) row
    // matching, unfolding the details it's in. Reports if it moved.
    focusMatch(from, step, match) {
      const stops = [...this.$root.querySelectorAll(this.nav.stops)].filter(listReachable);
      for (let j = this.stopsFrom(from, step, stops) + step; j >= 0 && j < stops.length; j += step) {
        if (!match(stops[j])) continue;
        listFocus(stops[j]);
        return true;
      }
      return false;
    },

    // focusGroup moves the focus to the first row of the next group, or
    // back to the first of the current one, then of the one before.
    // Reports if it moved.
    focusGroup(from, step, groups) {
      const firsts = [...this.$root.querySelectorAll(groups)]
        // Folded groups (Archived, Ended) open when gone into.
        .map((g) => listByPosition([...g.querySelectorAll(this.nav.stops)].filter(this.nav.openFolded ? listReachable : listShown))[0])
        .filter(Boolean);
      const stops = this.navStops();
      const i = this.stopsFrom(from, step, stops);
      const at = stops[i];
      let next;
      if (step > 0) {
        next = firsts.find((f) => (at ? at.compareDocumentPosition(f) & Node.DOCUMENT_POSITION_FOLLOWING : i < 0));
      } else {
        next = firsts.findLast((f) => (at ? f !== at && f.compareDocumentPosition(at) & Node.DOCUMENT_POSITION_FOLLOWING : true));
      }
      if (!next) return false;
      listFocus(next);
      return true;
    },

    // focusInView focuses the top (H), middle (M) or bottom (L) row in view,
    // under the sticky headers.
    focusInView(which) {
      const sticky = this.stickyHeight();
      const rows = this.navStops().filter((el) => {
        const r = el.getBoundingClientRect();
        return r.top >= sticky && r.bottom <= window.innerHeight;
      });
      if (!rows.length) return;
      let el = which === "H" ? rows[0] : rows.at(-1);
      if (which === "M") {
        const mid = (sticky + window.innerHeight) / 2;
        const dist = (r) => Math.abs((r.getBoundingClientRect().top + r.getBoundingClientRect().bottom) / 2 - mid);
        el = rows.reduce((a, b) => (dist(b) < dist(a) ? b : a));
      }
      el.focus({ preventScroll: true });
    },

    // focusEdge focuses the first row, or the last one loaded.
    focusEdge(first) {
      const rows = this.navStops();
      const el = first ? rows[0] : rows.at(-1);
      if (!el) return;
      el.focus({ preventScroll: true });
      el.scrollIntoView({ block: "center", behavior: "smooth" });
    },

    // focusRow moves the focus a row down (step 1) or up (-1) from the one
    // holding from, as laid out: in a grid, to the card under (above) it,
    // the one nearest its column. Off the rows (nothing focused, a filter
    // chip…) it focuses the first row in view. Reports if it moved.
    focusRow(from, step) {
      const rows = this.navStops();
      const cur = from?.closest?.(this.nav.stops);
      if (!cur || !rows.includes(cur)) return this.focusFirst(rows);
      const r = cur.getBoundingClientRect();
      const below = rows
        .filter((s) => s !== cur)
        .map((s) => [s, s.getBoundingClientRect()])
        .filter(([, q]) => (step > 0 ? q.top > r.top + 1 : q.top < r.top - 1));
      if (!below.length) return false;
      const edge = step > 0 ? Math.min(...below.map(([, q]) => q.top)) : Math.max(...below.map(([, q]) => q.top));
      const cx = (r.left + r.right) / 2;
      const mid = (q) => Math.abs((q.left + q.right) / 2 - cx);
      const line = below.filter(([, q]) => Math.abs(q.top - edge) <= 1);
      const [next] = line.reduce((a, b) => (mid(b[1]) < mid(a[1]) ? b : a));
      this.focusStop(next);
      return true;
    },

    // focusSide moves the focus to the card left (step -1) or right (1) of
    // the one holding from, on the same line of a grid. Off the rows it
    // focuses the first one in view. Reports if it moved.
    focusSide(from, step) {
      const rows = this.navStops();
      const cur = from?.closest?.(this.nav.stops);
      if (!cur || !rows.includes(cur)) return this.focusFirst(rows);
      const r = cur.getBoundingClientRect();
      const side = rows
        .filter((s) => s !== cur)
        .map((s) => [s, s.getBoundingClientRect()])
        .filter(([, q]) => q.top < r.bottom && q.bottom > r.top && (step > 0 ? q.left >= r.right - 1 : q.right <= r.left + 1));
      if (!side.length) return false;
      const dist = (q) => (step > 0 ? q.left - r.right : r.left - q.right);
      const [next] = side.reduce((a, b) => (dist(b[1]) < dist(a[1]) ? b : a));
      this.focusStop(next);
      return true;
    },

    // focusFirst focuses the first row in view (under the sticky headers),
    // else the first one.
    focusFirst(rows) {
      const sticky = this.stickyHeight();
      const el = rows.find((s) => s.getBoundingClientRect().bottom > sticky) ?? rows[0];
      if (!el) return false;
      this.focusStop(el);
      return true;
    },

    focusStop(el) {
      el.focus({ preventScroll: true });
      el.scrollIntoView({ block: "center", behavior: "smooth" });
      return true;
    },
  };
}

// listDragSelect selects, from a row held (list pages, txRow) until the
// finger lifts, the rows from it to the one under the finger; the ones it
// leaves go back to how they were. Near the top or bottom it scrolls the
// page, selecting on. It's touch only: it stops the page from scrolling
// under the finger meanwhile (a non-passive touchmove).
function listDragSelect(sel, anchor, x, y) {
  const before = { ...sel.sel };
  let last = anchor;
  let raf = 0;
  let pending = false;
  // moved tells the finger left where it held, before which it doesn't
  // scroll (e.g. holding a row by the bottom edge).
  const x0 = x;
  const y0 = y;
  let moved = false;

  // update selects the range from the anchor to the row at (x, y).
  const update = () => {
    pending = false;
    const hit = document.elementFromPoint(x, y)?.closest(`${sel.cfg.root} [data-sel-ids]`);
    if (hit) last = hit;
    const list = sel.shownRows();
    const a = list.indexOf(anchor);
    const b = list.indexOf(last);
    if (a === -1 || b === -1) return;
    const [from, to] = a < b ? [a, b] : [b, a];
    list.forEach((r, i) => {
      if (i >= from && i <= to) sel.sel[r.id] = listRowIds(r);
      else if (before[r.id]) sel.sel[r.id] = before[r.id];
      else delete sel.sel[r.id];
    });
    sel.refresh();
  };
  const schedule = () => {
    if (!pending) {
      pending = true;
      requestAnimationFrame(update);
    }
  };

  // scroll moves the page while the finger is near an edge.
  const scroll = () => {
    raf = requestAnimationFrame(scroll);
    if (!moved) return;
    const header = document.querySelector("header")?.getBoundingClientRect();
    const bar = document.getElementById("sel-bar")?.getBoundingClientRect();
    const top = header?.height ? Math.max(0, header.bottom) : 0;
    const bottom = bar?.height ? bar.top : innerHeight;
    let dy = 0;
    if (y < top + LIST_DRAG_EDGE) dy = -LIST_DRAG_SPEED * Math.min(1, (top + LIST_DRAG_EDGE - y) / LIST_DRAG_EDGE);
    else if (y > bottom - LIST_DRAG_EDGE) dy = LIST_DRAG_SPEED * Math.min(1, (y - bottom + LIST_DRAG_EDGE) / LIST_DRAG_EDGE);
    if (dy) {
      const was = scrollY;
      scrollBy(0, dy);
      if (scrollY !== was) update();
    }
  };

  const move = (e) => {
    const t = e.touches[0];
    if (!t) return;
    if (e.cancelable) e.preventDefault();
    x = t.clientX;
    y = t.clientY;
    moved ||= Math.hypot(x - x0, y - y0) > 10;
    schedule();
  };
  const end = () => {
    cancelAnimationFrame(raf);
    document.removeEventListener("touchmove", move);
    document.removeEventListener("touchend", end);
    document.removeEventListener("touchcancel", end);
    // The click lifting the finger doesn't toggle the row it's on
    // (listNav.onSelectClick).
    last.dataset.heldAt = Date.now();
    anchor.dataset.heldAt = Date.now();
  };
  document.addEventListener("touchmove", move, { passive: false });
  document.addEventListener("touchend", end);
  document.addEventListener("touchcancel", end);
  raf = requestAnimationFrame(scroll);
}

document.addEventListener("alpine:init", () => {
  // listSel / listDeletes are the selection and the deletes of the list
  // pages but the transactions' (their own txSel / txs), set up by the page
  // shown (listPage).
  Alpine.store("listSel", makeListSel());
  Alpine.store("listDeletes", makeListDeletes());

  // listPage is a list page's root (components.ListPageAttrs): its keys
  // and selection, cfg as listNav's plus the stores' (makeListSel's,
  // makeListDeletes'): root, noun, editURL, pickURL, canEdit, deleteURL.
  Alpine.data("listPage", (cfg) => ({
    ...listNav({ sel: "listSel", dels: "listDeletes", stops: "[data-list-row]", shortcuts: "list-shortcuts", openFolded: true, ...cfg }),
    init() {
      Alpine.store("listSel").setup({
        root: cfg.root,
        noun: cfg.noun,
        dels: "listDeletes",
        editURL: cfg.editURL,
        pickURL: cfg.pickURL,
        canEdit: cfg.canEdit,
      });
      Alpine.store("listDeletes").setup({ url: cfg.deleteURL, noun: cfg.noun, stops: "[data-list-row]", styleID: "list-hidden" });
    },
  }));
});

// Holding a row of a list page (components.ListPageAttrs) on touch selects
// it, moving the finger on before lifting it selects the rows it goes over
// (listDragSelect). Delegated, the rows keep their own x-data. The
// transactions' rows have their own (txRow, with swiping).
const listHold = { timer: null, x: 0, y: 0, wrap: null };
function listUnhold() {
  clearTimeout(listHold.timer);
  listHold.timer = null;
}
document.addEventListener("pointerdown", (e) => {
  if (e.pointerType !== "touch" || e.target.closest("[role=menu]")) return;
  const wrap = e.target.closest("[data-list-page] [data-sel-ids]");
  if (!wrap) return;
  listUnhold();
  Object.assign(listHold, { x: e.clientX, y: e.clientY, wrap });
  listHold.timer = setTimeout(() => {
    listHold.timer = null;
    const sel = activeListSel();
    if (!sel) return;
    wrap.dataset.heldAt = Date.now();
    if (!sel.sel[wrap.id] || !sel.on) sel.toggle(wrap);
    navigator.vibrate?.(10);
    listDragSelect(sel, wrap, listHold.x, listHold.y);
  }, LIST_HOLD_MS);
});
document.addEventListener("pointermove", (e) => {
  if (listHold.timer && Math.hypot(e.clientX - listHold.x, e.clientY - listHold.y) > 10) listUnhold();
});
document.addEventListener("pointerup", listUnhold);
document.addEventListener("pointercancel", listUnhold);
// Holding a row is selecting it, not the browser's menu.
document.addEventListener("contextmenu", (e) => {
  const wrap = e.target.closest?.("[data-list-page] [data-sel-ids]");
  if (wrap && (listHold.timer || Date.now() - Number(wrap.dataset.heldAt ?? 0) < 1000)) e.preventDefault();
});

// The pending deletes are sent when leaving the page.
window.addEventListener("pagehide", () => Alpine.store("listDeletes")?.flush());
document.addEventListener("htmx:beforeHistorySave", () => Alpine.store("listDeletes")?.flush());

// The selection follows the list's re-renders, its rows painted again.
document.addEventListener("htmx:afterSettle", () => {
  for (const name of ["txSel", "listSel"]) {
    const sel = window.Alpine?.store(name);
    if (sel?.on) sel.refresh();
  }
});

// Bulk requests show the rows they act on busy.
document.addEventListener("htmx:beforeRequest", (e) => {
  const { requestConfig: cfg, xhr } = e.detail;
  if (!xhr || cfg?.verb !== "post") return;
  const sel = activeListSel();
  if (sel?.on && sel.count && sel.cfg.busy?.includes(cfg.path)) sel.markBusy(xhr);
});

// sel-drop (an answer's HX-Trigger) drops rows from the selection, e.g. the
// ones a bulk edit can't change, telling why.
document.addEventListener("sel-drop", (e) => {
  const sel = activeListSel();
  if (!sel) return;
  sel.drop(e.detail?.ids);
  if (e.detail?.message) sel.notify(e.detail.message);
});

// bulk-done (an answer's HX-Trigger): a bulk action got saved, the
// selection done.
document.addEventListener("bulk-done", (e) => {
  const sel = activeListSel();
  if (!sel) return;
  const { updated = 0, skipped = 0, message = "" } = e.detail ?? {};
  sel.clear();
  let text = message || `Updated ${updated} ${sel.noun(updated)}`;
  if (skipped) text += ` · ${skipped} skipped where it didn't fit`;
  sel.notify(text);
});

// Keep the keyboard focus on the same row across a list's re-renders.
let listRefocusId = null;
document.addEventListener("htmx:beforeSwap", () => {
  const a = document.activeElement;
  listRefocusId = a?.matches?.("[data-list-row]") ? (a.closest("[data-sel-ids]")?.id ?? null) : null;
});
document.addEventListener("htmx:afterSettle", () => {
  if (!listRefocusId) return;
  // Only when the swap took the focus away (the row replaced), not when
  // something else took it since.
  const a = document.activeElement;
  if (!a || a === document.body || !a.isConnected) listRowStop(document.getElementById(listRefocusId))?.focus({ preventScroll: true });
  listRefocusId = null;
});

// delete-kept (a delete's HX-Trigger): the rows of the ids it kept (e.g. an
// item on transactions) show again, hidden meanwhile by the undo.
document.addEventListener("delete-kept", (e) => {
  const kept = new Set(e.detail?.ids ?? []);
  if (!kept.size) return;
  for (const name of ["txs", "listDeletes"]) {
    const dels = window.Alpine?.store(name);
    if (!dels) continue;
    const back = [...dels.hidden].filter((id) => listRowIds(document.getElementById(id)).some((x) => kept.has(x)));
    if (back.length) dels.show(back);
  }
});
