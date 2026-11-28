// Transactions page: deleting with undo, swiping rows on touch screens,
// selecting rows to edit or delete them together, and keyboard shortcuts.
// Every action answers the whole list (HX-Retarget), so requests just need
// some target.

const UNDO_MS = 5000;
// txDeleteSeq tells the deletes sent apart, for their answers.
let txDeleteSeq = 0;
const SWIPE_PX = 90;
// HOLD_MS is how long holding a row (touch) takes to select it.
const HOLD_MS = 450;

// txRowIds are the transactions of a row (its wrapper, [data-sel-ids]): one,
// or both legs of a transfer pair.
function txRowIds(el) {
  return (el?.dataset.selIds ?? el?.dataset.id ?? "").split(" ").filter(Boolean);
}

// txSend sends a request whose answer (the list, HX-Retarget) doesn't go
// to a row, resolving to whether it went through and the error message.
function txSend(verb, url, values) {
  const key = String(++txDeleteSeq);
  return new Promise((resolve) => {
    const done = (e) => {
      if (e.detail.requestConfig?.headers?.["X-Tx-Req"] !== key) return;
      document.removeEventListener("htmx:afterRequest", done);
      const xhr = e.detail.xhr;
      const ok = !!xhr && xhr.status > 0 && xhr.status < 400;
      resolve({ ok, error: ok ? "" : xhr?.responseText?.trim() || "Something went wrong, try again." });
    };
    document.addEventListener("htmx:afterRequest", done);
    htmx.ajax(verb, url, { target: "#tx-sel-sink", swap: "innerHTML", values, headers: { "X-Tx-Req": key } });
  });
}

// txSelectionValues is the selection (txSel) as sent with a bulk action:
// its rows' ids, or every row the page's filter matches.
function txSelectionValues() {
  return Alpine.store("txSel").values();
}

function txURL(id, action) {
  return action ? `/transactions/${id}/${action}` : `/transactions/${id}`;
}

// txRequest sends an action of a row, from it so it shows busy meanwhile
// (its hx-indicator).
function txRequest(verb, url, el) {
  return htmx.ajax(verb, url, { source: el, target: el, swap: "outerHTML" });
}

function txDetailsURL(id) {
  return `/transactions/${encodeURIComponent(id)}/details`;
}

// setTxParam keeps the open details in the url (?tx=), so reloading the page
// opens them again.
function setTxParam(id) {
  const u = new URL(location.href);
  if (id) u.searchParams.set("tx", id);
  else u.searchParams.delete("tx");
  if (u.href !== location.href) history.replaceState(history.state, "", u);
}

// closeTxDetails closes the open details drawer, if any.
function closeTxDetails() {
  const el = document.querySelector("[data-tx-details]");
  if (el) Alpine.$data(el).close();
}

// Clicks on these, in a row, do their own thing instead of opening the
// row's details.
const TX_ROW_CONTROLS = "button, a, input, select, textarea, label, [role=menu], [tabindex]:not([data-tx-row])";

document.addEventListener("alpine:init", () => {
  // txs holds the deletes waiting out their undo delay, all sent at once
  // when it ends (each delete restarts it), or undone together. Their rows
  // stay in the DOM, hidden by a stylesheet out of the swapped list, so
  // undoing is instant and the list re-rendering (other actions, the delete's
  // answer) never shows them back.
  Alpine.store("txs", {
    // pending is the deletes the toast offers to undo, as {ids, el, label}:
    // the row's transactions and its element's id.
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

    remove(el) {
      this.removeMany([el]);
    },

    // removeMany deletes rows (their wrappers) with one undo.
    removeMany(els) {
      const rows = els.filter((el) => el?.id && txRowIds(el).length && !this.hidden.has(el.id));
      if (!rows.length) return;
      // The focus in a row (e.g. its menu's Delete) goes on to the next
      // row, as deleting with the key does, rather than to the page.
      const focused = rows.find((el) => el.contains(document.activeElement));
      if (focused) txNeighbor(focused.querySelector("[data-tx-row]"))?.focus({ preventScroll: true });
      for (const el of rows) this.pending.push({ ids: txRowIds(el), el: el.id, label: el.dataset.label });
      this.hide(rows.map((el) => el.id));
      clearTimeout(this.timer);
      this.timer = setTimeout(() => this.commit(), UNDO_MS);
      this.countDown();
      const n = this.pending.length;
      this.toast = {
        text: n === 1 ? `Deleted “${this.pending[0].label}”` : `Deleted ${n} transactions`,
        key: (this.toast?.key ?? 0) + 1,
      };
    },

    // countDown (re)starts the seconds the toast shows.
    countDown() {
      this.deadline = Date.now() + UNDO_MS;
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
      const key = String(++txDeleteSeq);
      const done = (e) => {
        if (e.detail.requestConfig?.headers?.["X-Tx-Delete"] !== key) return;
        document.removeEventListener("htmx:afterRequest", done);
        if (!e.detail.successful) this.show(els);
      };
      document.addEventListener("htmx:afterRequest", done);
      htmx.ajax("POST", "/transactions/delete", {
        target: "#tx-list",
        swap: "outerHTML",
        values: { id: ids },
        headers: { "X-Tx-Delete": key },
      });
    },

    // flush sends the pending deletes right away, when leaving the page.
    flush() {
      clearTimeout(this.timer);
      this.stopCountDown();
      if (this.pending.length) {
        const body = new URLSearchParams(this.pending.flatMap((p) => p.ids.map((id) => ["id", id])));
        fetch("/transactions/delete", { method: "POST", body, keepalive: true });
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
      let style = document.getElementById("tx-hidden");
      if (!style) {
        style = document.createElement("style");
        style.id = "tx-hidden";
        document.head.append(style);
      }
      style.textContent = [...this.hidden].map((id) => `#${CSS.escape(id)}{display:none!important}`).join("");
    },
  });

  // txSel is the rows selected to edit or delete together: some rows (by
  // their wrapper's id, [data-sel-ids]), or all of the rows the filter
  // matches, loaded or not (the summary's count, sent as the filter and
  // checked by the server). Rows show it as data-selected (paint), kept
  // across the list's re-renders; changing the filters clears it.
  Alpine.store("txSel", {
    on: false,
    // sel maps the selected rows' element ids to their transactions' ids.
    sel: {},
    all: false,
    // total is how many rows the filter matches, loaded is how many (top
    // level) rows are; both read from the list (refresh).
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
    // picking is the field picked for them all from the bar
    // (views.TxBulkPicker in #tx-sel-pick), "" when none is open.
    picking: "",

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
      const rows = this.rows().filter((r) => txShown(r.querySelector("[data-tx-row]")));
      const from = rows.findIndex((r) => r.id === this.visual);
      const to = rows.indexOf(el);
      if (from === -1 || to === -1) return;
      this.sel = { ...this.base };
      for (const r of rows.slice(Math.min(from, to), Math.max(from, to) + 1)) this.sel[r.id] = txRowIds(r);
      this.last = el.id;
      this.refresh();
    },

    // rows are the selectable rows loaded, nested ones (transfer sides,
    // reimbursements) included; top only the list's own.
    rows(top = false) {
      const hidden = Alpine.store("txs").hidden;
      const sel = top ? "#tx-list [data-sel-top]" : "#tx-list [data-sel-ids]";
      return [...document.querySelectorAll(sel)].filter((el) => !hidden.has(el.id));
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
      const rows = this.rows().filter((r) => txShown(r.querySelector("[data-tx-row]")));
      const from = range && this.last ? rows.findIndex((r) => r.id === this.last) : -1;
      const to = rows.indexOf(el);
      if (from !== -1 && to !== -1) {
        for (const r of rows.slice(Math.min(from, to), Math.max(from, to) + 1)) this.sel[r.id] = txRowIds(r);
      } else if (this.sel[el.id]) {
        delete this.sel[el.id];
      } else {
        this.sel[el.id] = txRowIds(el);
      }
      this.last = el.id;
      this.refresh();
    },

    selectLoaded() {
      for (const r of this.rows(true)) this.sel[r.id] = txRowIds(r);
      this.refresh();
    },

    hasMore() {
      return (document.getElementById("tx-until")?.dataset.until ?? "all") !== "all";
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
      else {
        this.all = true;
        this.paint();
      }
    },

    countText() {
      if (this.all) return `All ${this.total} selected`;
      return this.count ? `${this.count} selected` : "Tap transactions to select them";
    },

    // refresh reads the list's counts again and paints the rows.
    refresh() {
      this.loaded = this.rows(true).length;
      this.total = Number(document.getElementById("tx-summary")?.dataset.total ?? 0);
      this.paint();
    },

    paint() {
      for (const el of document.querySelectorAll("#tx-list [data-sel-ids]")) {
        const on = this.on && (!!this.sel[el.id] || (this.all && el.hasAttribute("data-sel-top")));
        el.toggleAttribute("data-selected", on);
      }
    },

    values() {
      if (this.all) {
        const v = Object.fromEntries(new URLSearchParams(location.search));
        return { ...v, all: "1", expect: String(this.total) };
      }
      return { id: [...new Set(Object.values(this.sel).flat())] };
    },

    // edit opens the bulk edit drawer, which first drops the rows that can't
    // be edited (tx-sel-drop).
    edit() {
      if (!this.count) return;
      htmx.ajax("POST", "/transactions/bulk-edit/form", { target: "#drawer", swap: "innerHTML", values: this.values() });
    },

    // pick opens the bar's picker of field (handler.BulkEditPicker) setting
    // it on them all at once, which first drops the rows that can't be
    // edited (tx-sel-drop), opening nothing when none can.
    async pick(field) {
      if (!this.count) return;
      this.picking = field;
      await htmx.ajax("POST", `/transactions/bulk-edit/pick/${field}`, {
        target: "#tx-sel-pick",
        swap: "innerHTML",
        values: this.values(),
      });
      if (this.picking === field && !document.querySelector("#tx-sel-pick [data-bulk-pick]")) this.closePick();
    },

    closePick() {
      this.picking = "";
      const slot = document.getElementById("tx-sel-pick");
      if (slot) slot.innerHTML = "";
    },

    // selectRows selects rows (a day's, a month's: vid, vim), in place of
    // what visual mode had selected from where it started, ending it.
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
      for (const r of els) this.sel[r.id] = txRowIds(r);
      this.last = els.at(-1).id;
      this.refresh();
    },

    // review marks the selected reviewed, or sends them back to review when
    // none of the loaded ones needs it, through the bulk edit (the locked
    // ones left out; tx-bulk-done tells how many).
    review() {
      if (!this.count) return;
      const rows = this.all ? this.rows(true) : this.rows().filter((r) => this.sel[r.id]);
      this.reviewRows(rows, this.values());
    },

    // reviewRows marks rows reviewed (sent as values, their ids by default),
    // or back to review when none of them needs it.
    reviewRows(rows, values = { id: [...new Set(rows.flatMap(txRowIds))] }) {
      const needs = rows.some((r) => r.hasAttribute("data-review") || r.querySelector("[data-review]"));
      htmx.ajax("POST", "/transactions/bulk-edit", {
        target: "#drawer",
        swap: "innerHTML",
        values: { ...values, review: needs ? "reviewed" : "needs" },
      });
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

    // remove deletes the selected rows with an undo; all of the filter's
    // (not all loaded) once confirmed.
    async remove() {
      if (!this.count) return;
      if (!this.all) {
        const els = Object.keys(this.sel)
          .map((id) => document.getElementById(id))
          .filter(Boolean);
        this.clear();
        Alpine.store("txs").removeMany(els);
        return;
      }
      const n = this.total;
      if (!(await askConfirm(`Delete all ${n} transactions matching the filters? This can't be undone.`, { label: "Delete", del: true })))
        return;
      const { ok, error } = await txSend("POST", "/transactions/delete", this.values());
      if (ok) this.clear();
      this.notify(ok ? `Deleted ${n} transactions` : error);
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
  });

  // txTimeFilter is the time of day filter's range (views.txTimeFilter): a
  // preset sets both bounds, then submits the filters once.
  Alpine.data("txTimeFilter", () => ({
    presets: false,

    pick(from, to) {
      this.$root.querySelector("[name=time_from]").value = from;
      const t = this.$root.querySelector("[name=time_to]");
      t.value = to;
      this.presets = false;
      t.dispatchEvent(new Event("change", { bubbles: true }));
    },
  }));

  // txFilterBuilder shows the filters set as pills (txFilterSlot), the
  // others added from its menu: an added one opens its picker at once, and
  // goes away again when closed without a value.
  Alpine.data("txFilterBuilder", () => ({
    // q is the search's text (txSearch), read from the page before its
    // x-model sets it.
    q: "",
    shown: [],
    menuOpen: false,
    menuQ: "",
    menuStyle: "",

    init() {
      this.q = this.$root.querySelector("input[name=q]")?.value ?? "";
      this.shown = [...this.$root.querySelectorAll("[data-slot]")]
        .filter((s) => this.slotSet(s))
        .map((s) => s.dataset.slot);
      this.onViewportChange = () => this.menuOpen && this.placeMenu();
      window.addEventListener("scroll", this.onViewportChange, true);
      window.addEventListener("resize", this.onViewportChange);
    },

    destroy() {
      window.removeEventListener("scroll", this.onViewportChange, true);
      window.removeEventListener("resize", this.onViewportChange);
    },

    slot(key) {
      return this.$root.querySelector(`[data-slot="${key}"]`);
    },

    slotSet(slot) {
      return [...slot.querySelectorAll("input[name]")].some((i) => i.value.trim() !== "");
    },

    isShown(key) {
      return this.shown.includes(key);
    },

    itemShown(key, label) {
      const q = this.menuQ.trim().toLowerCase();
      return !this.isShown(key) && (q === "" || label.includes(q));
    },

    groupShown(items) {
      return items.some(([key, label]) => this.itemShown(key, label));
    },

    get noMenuMatches() {
      return ![...(this.$refs.menu?.querySelectorAll("[data-menu-item]") ?? [])].some((b) =>
        this.itemShown(b.dataset.key, b.dataset.label),
      );
    },

    add(key) {
      this.closeMenu();
      if (!this.isShown(key)) this.shown.push(key);
      // Once the pill shows (and the menu's click is done, or the picker's
      // click outside would close it again).
      setTimeout(() => {
        const slot = this.slot(key);
        const combo = slot?.querySelector('[x-data="combobox"]');
        if (combo) Alpine.$data(combo).show();
        else slot?.querySelector("input:not([type=hidden])")?.focus();
      });
    },

    // remove empties a filter's inputs and hides its pill.
    remove(key) {
      const slot = this.slot(key);
      this.shown = this.shown.filter((k) => k !== key);
      this.$refs.addFilter?.focus();
      if (!slot) return;
      const combo = slot.querySelector('[x-data="combobox"]');
      if (combo) {
        const none = combo.querySelector('[data-option][data-value=""]');
        if (none) Alpine.$data(combo).pick(none);
        return;
      }
      let changed = null;
      for (const i of slot.querySelectorAll("input[name]")) {
        if (i.value === "") continue;
        i.value = "";
        changed = i;
      }
      // The item filter is a hidden input alone, out of the form's inputs'
      // events: changing it still submits the form.
      changed?.dispatchEvent(new Event("change", { bubbles: true }));
    },

    // onComboClosed hides a pill closed without a value, e.g. added from
    // the menu then left.
    onComboClosed(ev) {
      const slot = ev.target.closest("[data-slot]");
      if (!slot) return;
      this.$nextTick(() => {
        if (!this.slotSet(slot)) this.shown = this.shown.filter((k) => k !== slot.dataset.slot);
      });
    },

    // A pill left without a value (e.g. the amounts) goes away.
    onSlotFocusOut(ev) {
      const slot = ev.currentTarget;
      if (slot.contains(ev.relatedTarget) || this.slotSet(slot)) return;
      this.shown = this.shown.filter((k) => k !== slot.dataset.slot);
    },

    toggleMenu() {
      this.menuOpen ? this.closeMenu() : this.openMenu();
    },

    openMenu() {
      this.menuQ = "";
      this.placeMenu();
      this.menuOpen = true;
      // Phones would open the keyboard over the menu.
      if (window.matchMedia("(hover: hover)").matches) {
        this.$nextTick(() => this.$refs.menuSearch.focus());
      }
    },

    closeMenu(refocus = false) {
      if (!this.menuOpen) return;
      this.menuOpen = false;
      if (refocus) this.$refs.addFilter.focus();
    },

    // placeMenu anchors the menu under its button (above it when there's
    // more room there), its height kept to the room it has.
    placeMenu() {
      const r = this.$refs.addFilter.getBoundingClientRect();
      const width = 256;
      const left = Math.max(8, Math.min(r.left, window.innerWidth - width - 8));
      const below = window.innerHeight - r.bottom - 14;
      const above = r.top - 14;
      const up = below < 280 && above > below;
      const vertical = up
        ? `bottom: ${window.innerHeight - r.top + 6}px`
        : `top: ${r.bottom + 6}px`;
      this.menuStyle = `position: fixed; left: ${left}px; ${vertical}; max-height: ${Math.max(160, up ? above : below)}px`;
    },

    visibleItems() {
      return [...this.$refs.menu.querySelectorAll("[data-menu-item]")].filter(
        (b) => b.offsetParent !== null,
      );
    },

    pickFirst() {
      this.visibleItems()[0]?.click();
    },

    moveFocus(step) {
      const items = [this.$refs.menuSearch, ...this.visibleItems()];
      const i = items.indexOf(document.activeElement);
      items[(i + step + items.length) % items.length]?.focus();
    },
  }));

  Alpine.data("txPage", () => ({
    // reviewOnly shows the review strips, when filtering by status=review.
    reviewOnly: false,
    // quickAddOpen shows the quick add drawer (views.QuickAddDrawer).
    quickAddOpen: false,
    activeFilters: 0,
    // pending is the first key of a two-key sequence (gg, ]r, cc…) waiting
    // for the next one, typed at pendingAt; count a count typed before a
    // key (5j), at countAt.
    pending: "",
    pendingAt: 0,
    // pendingTimer runs an operator key waiting for its object (r, a in
    // visual mode) on its own when nothing follows (TX_OP_MS); noWait is
    // the key run so, not waiting again.
    pendingTimer: null,
    noWait: "",
    count: 0,
    countAt: 0,
    // jumps is vim's jump list: the rows (their wrappers' ids) the focus
    // jumped from (gg, G, ]r, ]m, H…), oldest first; jumpAt where Ctrl+o /
    // Ctrl+i are in it (jumps.length = past the newest).
    jumps: [],
    jumpAt: 0,

    // quickAddFromURL opens the quick add for ?quick (the PWA's shortcut),
    // dropped from the url so a reload doesn't open it again.
    quickAddFromURL() {
      const u = new URL(location.href);
      if (!u.searchParams.has("quick")) return;
      u.searchParams.delete("quick");
      history.replaceState(history.state, "", u);
      if (document.querySelector("[data-quick-add]")) this.quickAddOpen = true;
    },

    // syncFilters counts the filters set in the form (the search apart, the
    // date and amount ranges once each).
    syncFilters(form) {
      // namedItem: elements["item"] is the collection's item() method.
      const set = (name) => !!form.elements.namedItem(name)?.value?.trim();
      const keys = ["kind", "account", "category", "counterparty", "goal", "item", "tag", "status", "source", "receipt", "note", "paid", "window", "for"];
      this.activeFilters =
        keys.filter(set).length +
        (set("from") || set("to")) +
        (set("min") || set("max")) +
        (set("time_from") || set("time_to"));
      this.reviewOnly = form.elements.namedItem("status")?.value === "review";
    },

    // filterBy narrows the list to what got clicked in it (a category, an
    // account, a month…), keeping the other filters set.
    filterBy(set) {
      closeTxDetails();
      Alpine.store("txSel").clear();
      const params = new URLSearchParams(location.search);
      params.delete("tx");
      for (const [k, v] of Object.entries(set)) params.set(k, v);
      const url = `/transactions?${params}`;
      htmx
        .ajax("GET", url, { target: "#tx-body", swap: "innerHTML show:window:top" })
        .then(() => history.replaceState({ htmx: true }, "", url));
    },

    openDetails(id) {
      htmx.ajax("GET", txDetailsURL(id), { target: "#tx-details", swap: "innerHTML" });
    },

    // openEdit opens the drawer right in the transaction's edit form.
    openEdit(id) {
      htmx.ajax("GET", txURL(id, "edit"), { target: "#tx-details", swap: "innerHTML" });
    },

    // onSelectClick, before anything in the row gets the click: while
    // selecting, a click anywhere on a row toggles it; out of it, on a row's
    // tile turned check (txSelTile) starts selecting.
    onSelectClick(e) {
      const sel = Alpine.store("txSel");
      const box = e.target.closest?.("[data-sel-box]");
      const row = e.target.closest?.("[data-tx-row]");
      if (!row || (!sel.on && !box)) return;
      // A menu opened before selecting still works.
      if (!box && e.target.closest("[role=menu]")) return;
      e.preventDefault();
      e.stopPropagation();
      const wrap = row.closest("[data-sel-ids]");
      // The click ending a hold already selected it (txRow).
      if (Date.now() - Number(wrap?.dataset.heldAt ?? 0) < 600) return;
      sel.toggle(wrap, e.shiftKey);
    },

    // onClick opens the details of the row clicked, unless on one of its
    // controls, selecting its text or ending a swipe.
    onClick(e) {
      const row = e.target.closest?.("[data-tx-row][data-details]");
      if (!row || e.target.closest(TX_ROW_CONTROLS) || getSelection()?.toString()) return;
      if (Date.now() - Number(row.parentElement.dataset.swipedAt ?? 0) < 500) return;
      this.openDetails(row.dataset.details);
    },

    // toggleShortcuts opens or closes the keyboard shortcuts' dialog.
    toggleShortcuts() {
      const d = document.getElementById("tx-shortcuts");
      if (!d) return;
      if (d.open) d.close();
      else d.showModal();
    },

    onKey(e) {
      if (e.metaKey || e.altKey || e.defaultPrevented) return;
      const t = e.target;
      // The shortcuts' dialog takes no other key while open (Escape closes it).
      if (document.getElementById("tx-shortcuts")?.open) {
        if (e.key === "?") {
          e.preventDefault();
          this.toggleShortcuts();
        }
        return;
      }
      if (this.openCreateForm || this.quickAddOpen || document.querySelector("[data-tx-details], #drawer [data-drawer]")) return;
      if (e.ctrlKey) {
        if (e.shiftKey || t.closest?.("input, textarea, select, [contenteditable], form, [role=listbox], [role=menu]")) return;
        if (e.key === "o" || e.key === "i") {
          // Prevented either way: Ctrl+o would open a file.
          const sel = Alpine.store("txSel");
          if (this.jump(e.key === "o" ? -1 : 1, t) && sel.visual) sel.extendTo(document.activeElement?.closest?.("[data-sel-ids]"));
        } else if (!this.vimScroll(e.key, t)) return;
        e.preventDefault();
        return;
      }
      if (e.key === "Escape" && Alpine.store("txSel").on && !t.closest?.("input, textarea, select, [role=listbox], [role=menu]")) {
        e.preventDefault();
        // An open picker of the bar closes first.
        if (Alpine.store("txSel").picking) Alpine.store("txSel").closePick();
        else Alpine.store("txSel").clear();
        return;
      }
      if (e.key === "/" && !t.closest?.("input, textarea, select, [contenteditable]")) {
        e.preventDefault();
        // The search opens itself (components.ExpandingSearch).
        window.dispatchEvent(new CustomEvent("search-open"));
        return;
      }
      if (t.closest?.("input, textarea, select, [contenteditable], form, [role=listbox], [role=menu]")) return;

      // Modifiers alone don't end a sequence (shift for R, G, *…).
      if (TX_MODIFIER_KEYS.has(e.key)) return;

      // Edit forms are data-tx too, without an id.
      const row = t.closest?.("[data-tx][data-id]");
      const d = row?.dataset ?? {};
      // The focused row's owner: its transaction, or a transfer pair's
      // wrapper (no data-tx of its own).
      const stop = t.closest?.("[data-tx-row]");
      const owner = stop?.closest("[data-tx], [data-sel-ids]");
      const sel = Alpine.store("txSel");
      const now = Date.now();

      // A count (5j, 3]r) waits for its key a moment.
      if (/^[1-9]$/.test(e.key) || (e.key === "0" && this.count && now - this.countAt < TX_SEQ_MS)) {
        this.count = now - this.countAt < TX_SEQ_MS ? Math.min(this.count * 10 + Number(e.key), 999) : Number(e.key);
        this.countAt = now;
        this.pending = "";
        e.preventDefault();
        return;
      }
      // A sequence's first keys wait for the next one a moment.
      const waiting = this.pending && now - this.pendingAt < TX_SEQ_MS ? this.pending : "";
      clearTimeout(this.pendingTimer);
      this.pending = "";
      let seq = waiting + e.key;
      // An operator not followed by an object (rj) does its own thing first.
      if (TX_OP_FALLBACK.has(waiting) && !this.isPrefix(seq, sel) && !TX_OBJECT_SEQ.test(seq)) {
        this.runAlone(waiting, t);
        seq = e.key;
      }
      if (this.noWait !== seq && this.isPrefix(seq, sel)) {
        this.pending = seq;
        this.pendingAt = now;
        if (this.count) this.countAt = now;
        if (TX_OP_FALLBACK.has(seq)) {
          this.pendingTimer = setTimeout(() => {
            if (this.pending !== seq) return;
            this.pending = "";
            this.runAlone(seq, t);
          }, TX_OP_MS);
        }
        e.preventDefault();
        return;
      }
      // An operator on a day or a month: rid, dam, id / am in visual mode.
      const obj = TX_OBJECT_SEQ.exec(seq);
      if (obj && (obj[1] || sel.visual)) {
        this.count = 0;
        if (!this.onObject(obj[1] || "v", TX_OBJECTS[obj[2]], t)) return;
        e.preventDefault();
        return;
      }
      const n = this.count && now - this.countAt < TX_SEQ_MS ? this.count : 1;
      this.count = 0;
      // moves repeats a move n times, from where the focus goes each time.
      const moves = (fn) => {
        for (let i = 0; i < n; i++) if (!fn(document.activeElement)) break;
      };
      let moved = false;

      switch (seq) {
        case "?":
          this.toggleShortcuts();
          break;
        case "Enter":
          if (!t.matches?.("[data-tx-row][data-details]")) return;
          this.openDetails(t.dataset.details);
          break;
        case "n":
          this.openCreateForm = true;
          break;
        case "a":
          if (!document.querySelector("[data-quick-add]")) return;
          this.quickAddOpen = true;
          break;
        case "s": {
          const scan = document.querySelector("[data-receipt-quick]");
          if (!scan) return;
          scan.click();
          break;
        }
        case "j":
        case "k":
          moves((f) => this.focusRow(f, seq === "j" ? 1 : -1));
          moved = true;
          break;
        case "gg":
        case "G":
          this.markJump(t);
          this.focusEdge(seq === "gg");
          moved = true;
          break;
        case "]r":
        case "[r":
          this.markJump(t);
          moves((f) => this.focusMatch(f, seq[0] === "]" ? 1 : -1, txRowNeedsReview));
          moved = true;
          break;
        case "]o":
        case "[o":
          this.markJump(t);
          moves((f) => this.focusMatch(f, seq[0] === "]" ? 1 : -1, txRowOverdue));
          moved = true;
          break;
        case "]m":
        case "[m":
          this.markJump(t);
          moves((f) => this.focusGroup(f, seq[0] === "]" ? 1 : -1, TX_MONTHS));
          moved = true;
          break;
        case "]d":
        case "[d":
          this.markJump(t);
          moves((f) => this.focusGroup(f, seq[0] === "]" ? 1 : -1, TX_DAYS));
          moved = true;
          break;
        case "H":
        case "M":
        case "L":
          this.markJump(t);
          this.focusInView(seq);
          moved = true;
          break;
        case "zz": {
          const el = t.closest?.(TX_STOPS);
          if (!el) return;
          el.scrollIntoView({ block: "center", behavior: "smooth" });
          break;
        }
        case "e":
          if (sel.on && sel.count) {
            sel.edit();
            break;
          }
          if (!row) return;
          this.openEdit(d.id);
          break;
        case "f":
          if (!("scheduled" in d)) return;
          this.act({ kind: "fulfill" }, row);
          break;
        case "r":
          if (sel.on && sel.count) {
            sel.review();
            break;
          }
          if (!row) return;
          this.act({ kind: "review", verb: "review" in d ? "PUT" : "DELETE" }, row);
          break;
        case "R":
          this.act({ kind: "reviewNext" }, row, t);
          break;
        case ".":
          if (!txLastAction) return;
          this.act(txLastAction, row, t);
          break;
        case "cc":
        case "cp":
        case "ca":
        case "cd":
          // While selecting, for them all from the bar.
          if (sel.on && sel.count) {
            sel.pick(TX_PICK_KEYS[seq]);
            break;
          }
          if (!stop) return;
          this.pickInDetails(stop.dataset.details, TX_PICK_KEYS[seq]);
          break;
        case "t":
          if (sel.on && sel.count) {
            sel.pick("tags");
            break;
          }
          if (!stop) return;
          this.tagInDetails(stop.dataset.details);
          break;
        case "yy":
          if (!row) return;
          this.duplicate(d.id);
          break;
        case "J":
          // As vim joins lines: an imported one into one already there.
          if (!row || !("mergeable" in d)) return;
          this.mergeInDetails(d.id);
          break;
        case "u":
          if (!this.undo()) return;
          break;
        case "gp":
        case "gc":
        case "ga": {
          const key = { gp: "counterparty", gc: "category", ga: "account" }[seq];
          const v = owner?.dataset[key];
          if (!v) return;
          this.filterBy({ [key]: v });
          break;
        }
        case "-": {
          const clear = document.querySelector("[data-tx-clear-filters]");
          if (!this.activeFilters || !clear) return;
          clear.click();
          break;
        }
        case "v":
        case "V":
          if (sel.visual) sel.visual = null;
          else sel.startVisual(t.closest?.("[data-sel-ids]"));
          break;
        case "o": {
          // As vim's: the other end of the visual selection, the focused row
          // becoming where it started, the rows selected the same.
          if (!sel.visual) return;
          const cur = t.closest?.("[data-sel-ids]");
          const start = document.getElementById(sel.visual);
          const stop = start && [...start.querySelectorAll(TX_STOPS)].find((s) => s.closest("[data-sel-ids]") === start);
          if (!cur?.id || !stop) return;
          sel.visual = cur.id;
          stop.focus({ preventScroll: true });
          stop.scrollIntoView({ block: "center", behavior: "smooth" });
          break;
        }
        case " ":
          // Space only selects while selecting, else it scrolls the page.
          if (!sel.on) return;
        // falls through
        case "x":
        case "X": {
          const wrap = t.closest?.("[data-sel-ids]");
          if (!wrap) return;
          // Toggling by hand ends visual mode, keeping what it selected.
          sel.visual = null;
          sel.toggle(wrap, e.shiftKey);
          break;
        }
        case "d":
          // Only reached while selecting (else d waits for dd, did…).
          if (!sel.on || !sel.count) return;
          sel.remove();
          break;
        case "dd":
          if (!row) return;
          this.focusRow(t, 1) || this.focusRow(t, -1);
          Alpine.store("txs").remove(row);
          break;
        case "Delete":
        case "Backspace":
          if (sel.on) {
            sel.remove();
            break;
          }
          if (!row) return;
          this.focusRow(t, 1) || this.focusRow(t, -1);
          Alpine.store("txs").remove(row);
          break;
        default:
          return;
      }
      e.preventDefault();
      // Visual mode selects from where it started to the focused row.
      if (moved && sel.visual) sel.extendTo(document.activeElement?.closest?.("[data-sel-ids]"));
    },

    // isPrefix reports if seq waits for more keys: a two-key sequence's
    // first, an operator (d, r) and its i / a, i / a alone in visual mode.
    // While rows are selected d and r act on them at once, as vim's visual
    // mode does.
    isPrefix(seq, sel) {
      if (TX_SEQ_PREFIXES.has(seq) || (!!sel.visual && /^[ia]$/.test(seq))) return true;
      if (sel.on && sel.count) return false;
      return seq === "d" || seq === "r" || /^[dr][ia]$/.test(seq);
    },

    // runAlone runs an operator key waiting for its object as if typed on
    // its own (r reviews, a quick adds).
    runAlone(key, target) {
      this.noWait = key;
      try {
        this.onKey({ key, target, shiftKey: false, ctrlKey: false, metaKey: false, altKey: false, preventDefault() {} });
      } finally {
        this.noWait = "";
      }
    },

    // onObject does op on the rows of the group (TX_DAYS, TX_MONTHS) holding
    // from: selects them (v), deletes them with one undo (d) or marks them
    // reviewed, back to review when none needs it (r). Reports if it did.
    onObject(op, groups, from) {
      const group = from?.closest?.(groups);
      if (!group || !this.$root.contains(group)) return false;
      const sel = Alpine.store("txSel");
      const rows = sel.rows(true).filter((r) => group.contains(r));
      if (!rows.length) return false;
      switch (op) {
        case "v":
          sel.selectRows(rows);
          break;
        case "r":
          sel.reviewRows(rows);
          break;
        case "d": {
          // The focus goes on past the group, its rows all going.
          const stops = [...this.$root.querySelectorAll(TX_STOPS)].filter((s) => txShown(s) && !group.contains(s));
          const next =
            stops.find((s) => group.compareDocumentPosition(s) & Node.DOCUMENT_POSITION_FOLLOWING) ??
            stops.findLast((s) => group.compareDocumentPosition(s) & Node.DOCUMENT_POSITION_PRECEDING);
          Alpine.store("txs").removeMany(rows);
          next?.focus({ preventScroll: true });
          break;
        }
        default:
          return false;
      }
      return true;
    },

    // act does an action on a row and keeps it for "." to repeat: fulfill,
    // review (its verb, so it marks reviewed again rather than toggling),
    // reviewNext (R), a pick (a quick pick saved in the details, recorded
    // by the htmx:configRequest listener).
    act(action, row, from) {
      const id = row?.dataset.id;
      switch (action.kind) {
        case "fulfill":
          if (!row || !("scheduled" in row.dataset)) return;
          txRequest("PUT", txURL(id, "fulfill"), row);
          break;
        case "review":
          if (!row) return;
          txRequest(action.verb, txURL(id, "reviewed"), row);
          break;
        case "reviewNext":
          // Marked reviewed, the list re-renders: the next one is looked
          // for once it has (from the row, refocused, or the top when the
          // list dropped it).
          if (row && "review" in row.dataset) {
            txThen = () => this.focusMatch(document.activeElement, 1, txRowNeedsReview);
            txRequest("PUT", txURL(id, "reviewed"), row);
          } else {
            this.focusMatch(from ?? document.activeElement, 1, txRowNeedsReview);
          }
          break;
        case "pick":
          if (!row) return;
          // The answer is the details' panel, not open here: only the list
          // (out of band) is taken.
          htmx.ajax("PUT", `/transactions/${encodeURIComponent(id)}/pick/${action.field}`, {
            source: row,
            target: row,
            swap: "none",
            values: action.values,
          });
          break;
        default:
          return;
      }
      txLastAction = action;
    },

    // pickInDetails opens the transaction's details, then its quick pick
    // of field (views.QuickPick), when it can change there.
    async pickInDetails(id, field) {
      if (!id) return;
      await htmx.ajax("GET", txDetailsURL(id), { target: "#tx-details", swap: "innerHTML" });
      const pick = await txWaitFor(`#pick-tx-${field}-${CSS.escape(id)}`);
      if (pick?.matches("button")) pick.click();
    },

    // tagInDetails opens the transaction's details in its new tag input.
    async tagInDetails(id) {
      if (!id) return;
      await htmx.ajax("GET", txDetailsURL(id), { target: "#tx-details", swap: "innerHTML" });
      const input = await txWaitFor(`#txd-tags-${CSS.escape(id)} input[name=add]`);
      input?.focus();
    },

    // mergeInDetails opens the transaction's details in the picker of the
    // one to merge it into (views.ImportMergePicker), as the details'
    // "Merge into an existing one…" does, Back going to the details.
    async mergeInDetails(id) {
      await htmx.ajax("GET", txDetailsURL(id), { target: "#tx-details", swap: "innerHTML" });
      if (!(await txWaitFor("#txd-panel"))) return;
      htmx.ajax("GET", `/transactions/${encodeURIComponent(id)}/merge?from=details`, { target: "#txd-panel", swap: "innerHTML" });
    },

    // duplicate opens the create form filled with the transaction, as its
    // menu's Duplicate does.
    duplicate(id) {
      this.openCreateForm = true;
      htmx.ajax("GET", txURL(id, "duplicate"), { target: "#tx-create", swap: "innerHTML" });
    },

    // undo takes back the deletes the toast offers to undo (focusing the
    // first row back), else the last quick add. Reports if there was one.
    undo() {
      const txs = Alpine.store("txs");
      if (txs.toast && txs.pending.length) {
        const first = txs.pending[0].el;
        txs.undo();
        document.querySelector(`#${CSS.escape(first)} [data-tx-row]`)?.focus({ preventScroll: true });
        return true;
      }
      const quick = Alpine.store("quickAdd");
      if (quick.toast?.ids?.length) {
        quick.undo();
        return true;
      }
      return false;
    },

    // jumpKey is what the jump list keeps of the row holding el: its
    // wrapper's id (a transaction's, the upcoming section's), as the list's
    // rows get swapped.
    jumpKey(el) {
      const stop = el?.closest?.(TX_STOPS);
      if (!stop || !this.$root.contains(stop)) return null;
      return stop.closest("[id]")?.id ?? null;
    },

    // jumpStop is the row a jump list key stands for, null once gone.
    jumpStop(key) {
      const wrap = document.getElementById(key);
      if (!wrap || !this.$root.contains(wrap)) return null;
      if (wrap.matches(TX_STOPS)) return wrap;
      return [...wrap.querySelectorAll(TX_STOPS)].find((s) => s.closest("[id]") === wrap) ?? null;
    },

    // markJump records the row the focus is about to jump from, as vim
    // does: once (an older entry of it dropped), as the newest, Ctrl+o
    // going back from there.
    markJump(from) {
      const key = this.jumpKey(from);
      if (!key) return;
      this.jumps = this.jumps.filter((k) => k !== key);
      this.jumps.push(key);
      if (this.jumps.length > TX_JUMPS_MAX) this.jumps.shift();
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
        if (!stop || !txReachable(stop)) {
          this.jumps.splice(i, 1);
          if (step > 0) i--;
          continue;
        }
        this.jumpAt = i;
        txFocus(stop);
        return true;
      }
      return false;
    },

    // vimScroll scrolls the page as vim does for Ctrl+key: e/y a row, d/u
    // half a screen, f/b a screen (less the sticky headers, so no row is
    // skipped). A focused row scrolled out of view hands the focus on to the
    // nearest one in view. Reports if key is one of them.
    vimScroll(key, from) {
      const sticky = txStickyHeight();
      const page = window.innerHeight - sticky;
      const steps = { e: 64, y: -64, d: page / 2, u: -page / 2, f: page, b: -page };
      const by = steps[key];
      if (by === undefined) return false;
      window.scrollBy({ top: by, behavior: key === "e" || key === "y" ? "instant" : "smooth" });

      const cur = from.closest?.(TX_STOPS);
      if (!cur || !this.$root.contains(cur)) return true;
      // Where the page ends up once scrolled (a smooth scroll is still going).
      const top = Math.max(0, Math.min(window.scrollY + by, document.documentElement.scrollHeight - window.innerHeight));
      const shift = top - window.scrollY;
      const inView = (el) => {
        const r = el.getBoundingClientRect();
        return r.top - shift >= sticky && r.bottom - shift <= window.innerHeight;
      };
      if (inView(cur)) return true;
      const rows = [...this.$root.querySelectorAll(TX_STOPS)].filter(txShown).filter(inView);
      const next = by > 0 ? rows[0] : rows.at(-1);
      next?.focus({ preventScroll: true });
      return true;
    },

    // stopsFrom is the shown stops and the index to go on from, step away:
    // the one holding from, else the nearest one in the direction (off the
    // rows, e.g. a month's header), else before the first / after the last.
    stopsFrom(from, step, stops) {
      let i = stops.indexOf(from?.closest?.(TX_STOPS));
      if (i !== -1) return i;
      if (from instanceof Node && this.$root.contains(from) && from !== this.$root) {
        const after = stops.findIndex((r) => from.compareDocumentPosition(r) & Node.DOCUMENT_POSITION_FOLLOWING);
        return step > 0 ? (after === -1 ? stops.length : after) - 1 : after === -1 ? stops.length : after;
      }
      return step > 0 ? -1 : stops.length;
    },

    // focusMatch moves the focus to the next (step 1) or previous (-1) row
    // matching (txRowNeedsReview, txRowOverdue), unfolding the upcoming
    // section it's in. Reports if it moved.
    focusMatch(from, step, match) {
      const stops = [...this.$root.querySelectorAll(TX_STOPS)].filter(txReachable);
      for (let j = this.stopsFrom(from, step, stops) + step; j >= 0 && j < stops.length; j += step) {
        if (!match(stops[j])) continue;
        txFocus(stops[j]);
        return true;
      }
      return false;
    },

    // focusGroup moves the focus to the first row of the next group (a
    // month, a day, an upcoming section), or back to the first of the
    // current one, then of the one before. Reports if it moved.
    focusGroup(from, step, groups) {
      const firsts = [...this.$root.querySelectorAll(groups)]
        .map((g) => [...g.querySelectorAll(TX_STOPS)].find(txShown))
        .filter(Boolean);
      const stops = [...this.$root.querySelectorAll(TX_STOPS)].filter(txShown);
      const i = this.stopsFrom(from, step, stops);
      const at = stops[i];
      let next;
      if (step > 0) {
        next = firsts.find((f) => (at ? at.compareDocumentPosition(f) & Node.DOCUMENT_POSITION_FOLLOWING : i < 0));
      } else {
        next = firsts.findLast((f) => (at ? f !== at && f.compareDocumentPosition(at) & Node.DOCUMENT_POSITION_FOLLOWING : true));
      }
      if (!next) return false;
      txFocus(next);
      return true;
    },

    // focusInView focuses the top (H), middle (M) or bottom (L) row in view,
    // under the sticky headers.
    focusInView(which) {
      const sticky = txStickyHeight();
      const rows = [...this.$root.querySelectorAll(TX_STOPS)].filter(txShown).filter((el) => {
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

    // focusEdge focuses the first row (the upcoming section's header when
    // there's one), or the last one loaded.
    focusEdge(first) {
      const rows = [...this.$root.querySelectorAll(TX_STOPS)].filter(txShown);
      const el = first ? rows[0] : rows.at(-1);
      if (!el) return;
      el.focus({ preventScroll: true });
      el.scrollIntoView({ block: "center", behavior: "smooth" });
    },

    // focusRow moves the focus step rows away from the one holding from (or
    // to the first row), skipping hidden ones. The upcoming section's header
    // (data-tx-stop) is one too, to open or fold it (Enter).
    // Reports if it moved.
    focusRow(from, step) {
      const stops = TX_STOPS;
      const rows = [...this.$root.querySelectorAll(stops)].filter(txShown);
      let cur = rows.indexOf(from.closest?.(stops));
      if (cur === -1 && from instanceof Node && this.$root.contains(from) && from !== this.$root) {
        // Off the rows (e.g. a month's header): from the nearest one in the
        // direction, going on from where the focus is.
        const after = rows.findIndex((r) => from.compareDocumentPosition(r) & Node.DOCUMENT_POSITION_FOLLOWING);
        cur = step > 0 ? (after === -1 ? rows.length : after) - 1 : after === -1 ? rows.length : after;
      }
      const next = cur === -1 ? rows[0] : rows[cur + step];
      if (!next) return false;
      next.focus({ preventScroll: true });
      next.scrollIntoView({ block: "center", behavior: "smooth" });
      return true;
    },
  }));

  // txDetails is the details drawer of a transaction (views.txDrawer), a
  // drawer (drawerBase, drawer.js) whose content (#txd-panel) is the
  // transaction's details or its edit form, each calling show() as it's
  // swapped in. Deleting acts on the transaction's row in the list, for its
  // undo.
  Alpine.data("txDetails", () => {
    const base = drawerBase();
    return {
      ...base,
      id: null,
      // mode is "view", "edit" or "split" (views.TxSplitPanel, saved on
      // every change); from is where the form was opened from: "details"
      // goes back to them, "menu" (a row) closes the drawer.
      mode: "view",
      from: null,

      // The panels' show() does what base.init would.
      init() {
        if (!this.drawerRoot().contains(document.activeElement)) this.opener = document.activeElement;
      },

      // form is the url the form was fetched from, the edit form's when
      // not set, kept in the url to open it again on reloading.
      show(id, mode, from = null, form = null) {
        // A form answered with its errors keeps the values it was opened with;
        // the split's are saved on every change.
        const opening = (mode === "edit" && this.mode !== "edit") || mode === "split";
        // Back closes the drawer, or leaves the form opened from the details
        // (its own entry) for them.
        const root = this.drawerRoot();
        const top = drawerHistory.top();
        if (top?.el !== root) drawerHistory.opened(root, (e) => this.back(e), "tx", id);
        else if (mode !== "view" && from === "details" && top.kind !== "child")
          drawerHistory.push({ el: root, kind: "child", back: (e) => this.back(e), form: form ?? txURL(id, "edit") });
        else if (mode === "view" && top.kind === "child") drawerHistory.drop(1);
        this.id = id;
        this.mode = mode;
        this.from = from;
        setTxParam(id);
        this.$nextTick(() => {
          if (opening) this.pristine = this.formState();
          if (mode === "edit") this.focusFirst();
          else this.drawerRoot().querySelector("[x-ref=close]")?.focus({ preventScroll: true });
        });
      },

      row() {
        return this.id && document.getElementById(`tx-${this.id}`);
      },

      panel(url) {
        return htmx.ajax("GET", url, { target: "#txd-panel", swap: "innerHTML" });
      },

      close(fromHistory = false) {
        setTxParam(null);
        this.opener = this.row()?.querySelector("[data-tx-row]") ?? this.opener;
        base.close.call(this, fromHistory);
      },

      // back is the browser's Back (drawerHistory): the edit form opened from
      // the details goes back to them, else closing.
      async back(entry) {
        if (!(await this.confirmDiscard())) return drawerHistory.push(entry);
        if (entry.kind === "child") this.panel(txDetailsURL(this.id));
        else this.close(true);
      },

      // cancel leaves the edit form: back to the details, or closing when
      // opened from the row.
      async cancel() {
        if (!(await this.confirmDiscard())) return;
        if (this.from === "menu") this.close();
        else this.panel(txDetailsURL(this.id));
      },

      escape(e) {
        if (e.defaultPrevented || confirmJustClosed() || datepickerOpen()) return;
        if (this.mode !== "view") this.cancel();
        else this.close();
      },

      saved() {
        if (this.from === "menu") this.close();
      },

      // reload gets the details again after an action changed them.
      reload(e) {
        if (e.detail.successful) this.panel(txDetailsURL(this.id));
      },

      // remove deletes with undo when the row is loaded, else right away.
      async remove() {
        const id = this.id;
        const row = this.row();
        if (row) {
          // The focus goes on to the next row, as deleting with the key.
          this.opener = txNeighbor(row.querySelector("[data-tx-row]")) ?? this.opener;
          base.close.call(this);
          setTxParam(null);
          Alpine.store("txs").remove(row);
          return;
        }
        // Not in the loaded list, so no undo: ask first.
        if (!(await askConfirm("Delete this transaction? This can't be undone.", { label: "Delete", del: true })))
          return;
        this.close();
        txRequest("DELETE", txURL(id), "#tx-list");
      },
    };
  });

  // txPickList moves between a drawer's picks ([data-pick], e.g. the
  // import merge's candidates) with j / k (or the arrows), Enter picking
  // the focused one; the first one focused on opening (not on touch
  // screens). The page's keys (txPage.onKey) stay off while a drawer is open.
  Alpine.data("txPickList", () => ({
    init() {
      if (!window.matchMedia("(hover: hover)").matches) return;
      // After txDetails.show() focused the close button.
      setTimeout(() => this.picks()[0]?.focus({ preventScroll: true }), 50);
    },

    picks() {
      return [...this.$root.querySelectorAll("[data-pick]")].filter((b) => b.offsetParent !== null);
    },

    key(e) {
      if (e.ctrlKey || e.metaKey || e.altKey || e.defaultPrevented) return;
      if (e.target.closest?.("input, textarea, select, [contenteditable], [role=listbox], [role=menu]")) return;
      const step = { j: 1, ArrowDown: 1, k: -1, ArrowUp: -1 }[e.key];
      if (!step) return;
      const picks = this.picks();
      if (!picks.length) return;
      e.preventDefault();
      const i = picks.indexOf(document.activeElement);
      const next = i === -1 ? picks[step > 0 ? 0 : picks.length - 1] : picks[Math.max(0, Math.min(picks.length - 1, i + step))];
      next.focus({ preventScroll: true });
      next.scrollIntoView({ block: "nearest", behavior: "smooth" });
    },
  }));

  // splitChips are who had an item of a split bill (views.splitItem):
  // picking everyone unpicks the others, picking someone unpicks everyone.
  Alpine.data("splitChips", () => ({
    pick(e) {
      const box = e.target;
      if (!box.checked) return;
      for (const other of this.$root.querySelectorAll("input[type=checkbox]")) {
        if (other !== box && (box.value === "all" || other.value === "all")) other.checked = false;
      }
    },
  }));

  // splitUnits are how many of an item's qty units each one had
  // (views.splitItemUnits): a step changes someone's, within what's left
  // (the user's), and saves the split.
  Alpine.data("splitUnits", (qty) => ({
    inputs() {
      return [...this.$root.querySelectorAll("input[data-id]")];
    },
    count(input) {
      return Number(input.value.split(":")[1]) || 0;
    },
    mine() {
      return qty - this.inputs().reduce((sum, i) => sum + this.count(i), 0);
    },
    step(btn, d) {
      const input = btn.closest("[data-units]").querySelector("input[data-id]");
      const n = this.count(input) + d;
      if (n < 0 || (d > 0 && this.mine() <= 0)) return;
      input.value = `${input.dataset.id}:${n}`;
      btn.closest("[data-units]").querySelector("[data-count]").textContent = n;
      this.refresh();
      input.dispatchEvent(new Event("change", { bubbles: true }));
    },
    // refresh dims the steps that can't be taken: − at 0, + with nothing
    // left (before the answer re-renders them).
    refresh() {
      const left = this.mine();
      this.$root.querySelector("[data-mine]").textContent = left;
      for (const row of this.$root.querySelectorAll("[data-units]")) {
        const n = this.count(row.querySelector("input[data-id]"));
        row.querySelector("[data-step='-1']").disabled = n <= 0;
        row.querySelector("[data-step='1']").disabled = left <= 0;
      }
    },
  }));

  // txRow is a transaction row; swiping it right fulfills it (or marks it
  // reviewed), left deletes it.
  Alpine.data("txRow", () => ({
    openMenu: false,
    openReimbursements: false,
    openBoughtBy: false,
    openTransferPair: false,
    dx: 0,
    x0: null,
    y0: null,
    swiping: false,
    holdTimer: null,

    // swipe binds the row to the pointer, with x-bind to keep each row's
    // markup short. Holding it still selects it (txSel).
    swipe: {
      "@pointerdown"(e) {
        this.down(e);
      },
      "@pointermove"(e) {
        this.move(e);
      },
      "@pointerup"() {
        this.up();
      },
      "@pointercancel"() {
        this.cancel();
      },
      // Holding a row is selecting it, not the browser's menu.
      "@contextmenu"(e) {
        if (this.holdTimer || Date.now() - Number(this.$root.dataset.heldAt ?? 0) < 1000) e.preventDefault();
      },
      ":style"() {
        return this.dx ? `transform: translateX(${this.dx}px)` : "";
      },
      ":class"() {
        return this.x0 === null ? "transition-transform" : "";
      },
    },

    get rightUrl() {
      const d = this.$root.dataset;
      if ("scheduled" in d) return txURL(d.id, "fulfill");
      if ("review" in d) return txURL(d.id, "reviewed");
      return null;
    },

    down(e) {
      if (e.pointerType !== "touch") return;
      this.x0 = e.clientX;
      this.y0 = e.clientY;
      this.swiping = false;
      clearTimeout(this.holdTimer);
      this.holdTimer = setTimeout(() => this.hold(), HOLD_MS);
    },

    // hold selects the row held, without the click ending it toggling it
    // back (txPage.onSelectClick) nor opening its details.
    hold() {
      this.holdTimer = null;
      if (this.swiping) return;
      const wrap = this.$root;
      wrap.dataset.heldAt = Date.now();
      wrap.dataset.swipedAt = Date.now();
      const sel = Alpine.store("txSel");
      if (!sel.sel[wrap.id] || !sel.on) sel.toggle(wrap);
      navigator.vibrate?.(10);
      // Moving the finger on, before lifting it, selects the rows it goes
      // over.
      txDragSelect(wrap, this.x0, this.y0);
      this.cancel();
    },

    // swipeLayer is revealed under the row while swiping, created on the
    // first swipe instead of rendered with every row.
    swipeLayer() {
      let layer = this.$root.querySelector(":scope > [data-swipe-layer]");
      if (!layer) {
        const right = "scheduled" in this.$root.dataset ? "Fulfill" : "Reviewed";
        layer = document.createElement("div");
        layer.dataset.swipeLayer = "";
        layer.className =
          "absolute inset-x-0 top-0 flex items-center justify-between px-5 rounded-2xl text-sm font-semibold transition-colors";
        layer.innerHTML =
          `<span class="inline-flex items-center gap-1.5 text-emerald-300"><span class="icon-check"></span>${right}</span>` +
          `<span class="inline-flex items-center gap-1.5 text-red-300">Delete<span class="icon-x"></span></span>`;
        this.$root.prepend(layer);
      }
      return layer;
    },

    paintSwipe() {
      const layer = this.swipeLayer();
      const [right, left] = layer.children;
      const past = Math.abs(this.dx) >= SWIPE_PX;
      layer.hidden = this.dx === 0;
      layer.style.height = `${this.$root.querySelector("[data-tx-row]").offsetHeight}px`;
      right.hidden = this.dx <= 0;
      left.hidden = this.dx >= 0;
      layer.style.backgroundColor =
        this.dx > 0
          ? `rgb(16 185 129 / ${past ? 0.4 : 0.15})`
          : `rgb(239 68 68 / ${past ? 0.4 : 0.15})`;
      left.style.marginLeft = "auto";
    },

    move(e) {
      if (this.x0 === null) return;
      const dx = e.clientX - this.x0;
      const dy = e.clientY - this.y0;
      if (Math.abs(dx) > 10 || Math.abs(dy) > 10) {
        clearTimeout(this.holdTimer);
        this.holdTimer = null;
      }
      // Selecting, rows don't swipe.
      if (Alpine.store("txSel").on) return;
      if (!this.swiping) {
        // Scrolling, leave it to the page.
        if (Math.abs(dy) > 10 && Math.abs(dy) > Math.abs(dx)) return this.cancel();
        if (Math.abs(dx) < 10) return;
        this.swiping = true;
      }
      const limit = SWIPE_PX * 1.5;
      this.dx = dx > 0 && !this.rightUrl ? 0 : Math.max(-limit, Math.min(limit, dx));
      this.paintSwipe();
    },

    up() {
      clearTimeout(this.holdTimer);
      this.holdTimer = null;
      if (this.x0 === null) return;
      // The click ending a swipe doesn't open the details (txPage.onClick).
      if (this.swiping) this.$root.dataset.swipedAt = Date.now();
      const dx = this.dx;
      this.cancel();
      if (dx <= -SWIPE_PX) {
        Alpine.store("txs").remove(this.$root);
      } else if (dx >= SWIPE_PX && this.rightUrl) {
        txRequest("PUT", this.rightUrl, this.$root);
      }
    },

    cancel() {
      clearTimeout(this.holdTimer);
      this.holdTimer = null;
      if (this.swiping) {
        this.dx = 0;
        this.paintSwipe();
      }
      this.x0 = null;
      this.dx = 0;
      this.swiping = false;
    },
  }));
});

window.addEventListener("pagehide", () => Alpine.store("txs")?.flush());
// Boosted navigation swaps the page without unloading it.
// While the list loads for the search / filters (the filters form, Clear,
// filterBy), the page has data-search-loading: the search shows a spinner, the
// list dims. Each request counts until its xhr ends (loaded, aborted by a
// newer one, failed).
const txLoading = new Set();
document.addEventListener("htmx:beforeRequest", (e) => {
  const { target, requestConfig: cfg, xhr } = e.detail;
  if (!xhr || cfg?.verb !== "get" || !["tx-list", "tx-body"].includes(target?.id)) return;
  if (!/^\/transactions(\?|$)/.test(cfg.path)) return;
  txLoading.add(xhr);
  document.documentElement.dataset.searchLoading = "";
  xhr.addEventListener("loadend", () => {
    txLoading.delete(xhr);
    // After the swap, done in htmx's own load handler.
    if (txLoading.size === 0) setTimeout(() => txLoading.size || delete document.documentElement.dataset.searchLoading);
  });
});

document.addEventListener("htmx:beforeHistorySave", () => Alpine.store("txs")?.flush());

// Bulk actions (txSel's review, the bulk edit's save, deleting all of the
// filter's) show the rows they act on busy.
document.addEventListener("htmx:beforeRequest", (e) => {
  const { requestConfig: cfg, xhr } = e.detail;
  if (!xhr || cfg?.verb !== "post" || !["/transactions/bulk-edit", "/transactions/delete"].includes(cfg.path)) return;
  const sel = window.Alpine?.store("txSel");
  if (sel?.on && sel.count) sel.markBusy(xhr);
});

// Re-rendering the list after changing a transaction keeps the older months
// loaded by scrolling (see handler.loadedTxListData).
document.addEventListener("htmx:configRequest", (e) => {
  const until = document.getElementById("tx-until")?.dataset.until;
  if (until) e.detail.headers["X-Tx-Until"] = until;
  // Re-rendered lists keep the upcoming groups open or folded.
  const upcoming = document.getElementById("tx-upcoming");
  if (upcoming) e.detail.headers["X-Tx-Upcoming"] = upcoming.open ? "open" : "closed";
  const later = document.getElementById("tx-upcoming-later");
  if (later) e.detail.headers["X-Tx-Upcoming-Later"] = later.open ? "open" : "closed";
  // Keep the URL the filters go into short.
  if (e.detail.elt.id === "tx-filters") {
    for (const [k, v] of Object.entries(e.detail.parameters)) {
      if (typeof v === "string" && v.trim() === "") delete e.detail.parameters[k];
    }
  }
});

// The selection follows the list's re-renders (and chunks loaded), cleared
// when the filters change, as the rows it had may be gone.
document.addEventListener("htmx:afterSettle", () => {
  const sel = window.Alpine?.store("txSel");
  if (sel?.on) sel.refresh();
});
document.addEventListener("htmx:afterRequest", (e) => {
  const cfg = e.detail.requestConfig;
  if (cfg?.verb !== "get" || cfg.path?.split("?")[0] !== "/transactions") return;
  window.Alpine?.store("txSel")?.clear();
});
// Opening the bulk edit dropped rows that can't be edited
// (handler.BulkEditTransactionsForm), telling why when none could.
document.addEventListener("tx-sel-drop", (e) => {
  const sel = Alpine.store("txSel");
  sel.drop(e.detail?.ids);
  if (e.detail?.message) sel.notify(e.detail.message);
});
// A bulk edit got saved (handler.BulkEditTransactions).
document.addEventListener("tx-bulk-done", (e) => {
  const sel = Alpine.store("txSel");
  const { updated = 0, skipped = 0 } = e.detail ?? {};
  sel.clear();
  let text = `Updated ${updated} ${updated === 1 ? "transaction" : "transactions"}`;
  if (skipped) text += ` · ${skipped} skipped where it didn't fit`;
  sel.notify(text);
});

// TX_DRAG_EDGE is how close (px) to the list's visible edges (under the
// header, above the selection bar) a drag selecting rows scrolls the page,
// faster the closer, up to TX_DRAG_SPEED px a frame.
const TX_DRAG_EDGE = 80;
const TX_DRAG_SPEED = 18;

// txDragSelect selects, from a row held (txRow.hold) until the finger
// lifts, the rows from it to the one under the finger; the ones it leaves
// go back to how they were. Near the top or bottom it scrolls the page,
// selecting on. It's touch only: it stops the page from scrolling under
// the finger meanwhile (a non-passive touchmove, as the rows' touch-action
// lets them pan).
function txDragSelect(anchor, x, y) {
  const sel = Alpine.store("txSel");
  const before = { ...sel.sel };
  let last = anchor;
  let raf = 0;
  let pending = false;
  // moved tells the finger left where it held, before which it doesn't
  // scroll (e.g. holding a row by the bottom edge).
  const x0 = x;
  const y0 = y;
  let moved = false;

  const rows = () => sel.rows().filter((r) => txShown(r.querySelector("[data-tx-row]")));

  // update selects the range from the anchor to the row at (x, y).
  const update = () => {
    pending = false;
    const hit = document.elementFromPoint(x, y)?.closest("#tx-list [data-sel-ids]");
    if (hit) last = hit;
    const list = rows();
    const a = list.indexOf(anchor);
    const b = list.indexOf(last);
    if (a === -1 || b === -1) return;
    const [from, to] = a < b ? [a, b] : [b, a];
    list.forEach((r, i) => {
      if (i >= from && i <= to) sel.sel[r.id] = txRowIds(r);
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
    const bar = document.getElementById("tx-sel-bar")?.getBoundingClientRect();
    const top = header?.height ? Math.max(0, header.bottom) : 0;
    const bottom = bar?.height ? bar.top : innerHeight;
    let dy = 0;
    if (y < top + TX_DRAG_EDGE) dy = -TX_DRAG_SPEED * Math.min(1, (top + TX_DRAG_EDGE - y) / TX_DRAG_EDGE);
    else if (y > bottom - TX_DRAG_EDGE) dy = TX_DRAG_SPEED * Math.min(1, (y - bottom + TX_DRAG_EDGE) / TX_DRAG_EDGE);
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
    // (txPage.onSelectClick).
    last.dataset.heldAt = Date.now();
    anchor.dataset.heldAt = Date.now();
  };
  document.addEventListener("touchmove", move, { passive: false });
  document.addEventListener("touchend", end);
  document.addEventListener("touchcancel", end);
  raf = requestAnimationFrame(scroll);
}

// TX_STOPS are where j/k move the focus: the rows and the upcoming
// section's header.
const TX_STOPS = "[data-tx-row], [data-tx-stop]";

// txNeighbor is the shown row (or stop) after the one of el, else the one
// before, to give the focus to when el's goes.
function txNeighbor(el) {
  const rows = [...document.querySelectorAll(TX_STOPS)].filter(txShown);
  const i = rows.indexOf(el?.closest?.(TX_STOPS));
  if (i === -1) return null;
  return rows[i + 1] ?? rows[i - 1] ?? null;
}

// The keys' timing and sequences (txPage.onKey): a count or a sequence's
// first key waits TX_SEQ_MS for the next.
const TX_SEQ_MS = 1000;
const TX_SEQ_PREFIXES = new Set(["g", "]", "[", "z", "y", "c"]);
const TX_MODIFIER_KEYS = new Set(["Shift", "Control", "Alt", "Meta", "CapsLock", "AltGraph"]);
// TX_JUMPS_MAX is how many rows the jump list (Ctrl+o / Ctrl+i) keeps.
const TX_JUMPS_MAX = 100;
// TX_PICK_KEYS are the quick picks (views.QuickPick*) cc / cp / ca / cd open.
const TX_PICK_KEYS = { cc: "category", cp: "counterparty", ca: "account", cd: "date" };
// The list's groups ]m / [m and ]d / [d go between: months (days) and the
// upcoming sections.
const TX_MONTHS = "[data-tx-month], #tx-upcoming-later, #tx-upcoming";
const TX_DAYS = "[data-tx-day], #tx-upcoming-later, #tx-upcoming";
// Operators on a day or a month (txPage.onObject): [op](i|a)(d|m), op d
// (delete) or r (review), none in visual mode (select). r and, in visual
// mode, a wait TX_OP_MS for an object before doing their own thing.
const TX_OBJECT_SEQ = /^([dr]?)[ia]([dm])$/;
const TX_OBJECTS = { d: TX_DAYS, m: TX_MONTHS };
const TX_OP_FALLBACK = new Set(["r", "a"]);
const TX_OP_MS = 500;

// txLastAction is what "." repeats (txPage.act).
let txLastAction = null;

// A quick pick saved (from the details) is what "." repeats then.
document.addEventListener("htmx:configRequest", (e) => {
  const m = e.detail.verb === "put" && e.detail.path.match(/^\/transactions\/[^/]+\/pick\/(\w+)$/);
  if (!m) return;
  const values = {};
  for (const [k, v] of Object.entries(e.detail.parameters ?? {})) values[k] = v;
  txLastAction = { kind: "pick", field: m[1], values };
});

// txWaitFor resolves with the element sel matches once it's there and
// settled (htmx processed it, the drawer done focusing its own), null after
// a couple of seconds.
function txWaitFor(sel, ms = 2000) {
  const end = Date.now() + ms;
  return new Promise((resolve) => {
    const look = () => {
      const el = document.querySelector(sel);
      if (el) setTimeout(() => resolve(el.isConnected ? el : document.querySelector(sel)), TX_SETTLE_MS);
      else if (Date.now() > end) resolve(null);
      else requestAnimationFrame(look);
    };
    look();
  });
}
const TX_SETTLE_MS = 150;

// txFocus focuses a row, unfolding the upcoming section it's in.
function txFocus(el) {
  for (let d = el.closest("details:not([open])"); d; d = d.parentElement?.closest("details:not([open])")) {
    d.open = true;
  }
  el.focus({ preventScroll: true });
  el.scrollIntoView({ block: "center", behavior: "smooth" });
}

// txReachable tells if a row shows, or would once the upcoming section
// folding it opens (nothing else hiding it).
function txReachable(el) {
  if (txShown(el)) return true;
  const folded = el.closest("details:not([open])");
  if (!folded || folded.offsetParent === null) return false;
  for (let n = el; n && n !== folded; n = n.parentElement) {
    if (getComputedStyle(n).display === "none") return false;
  }
  return true;
}

// txRowOverdue reports if a row is of an overdue transaction.
function txRowOverdue(row) {
  return !!row.closest("[data-tx]")?.hasAttribute("data-overdue");
}

// txRowNeedsReview reports if a row (a TX_STOPS one) is of a transaction
// needing review: its own, or a side of the transfer pair it heads.
function txRowNeedsReview(row) {
  const owner = row.closest("[data-tx], [data-sel-ids]");
  if (!owner) return false;
  if (owner.hasAttribute("data-review")) return true;
  return owner.id.startsWith("tx-pair-") && !!owner.querySelector("[data-review]");
}

// txShown tells if a row (or the upcoming section's header) shows: not in a
// hidden parent, nor in a folded details, whose content browsers may only
// hide with content-visibility (so it still has an offsetParent).
function txShown(el) {
  if (el.offsetParent === null) return false;
  const folded = el.closest("details:not([open])");
  return !folded || el.closest("summary")?.parentElement === folded;
}

// txStickyHeight is how much of the top of the screen the sticky nav and
// month header cover.
function txStickyHeight() {
  const rem = parseFloat(getComputedStyle(document.documentElement).fontSize) || 16;
  const month = document.querySelector("[data-tx-month-head]")?.offsetHeight ?? 0;
  return 4 * rem + month;
}

// --tx-month-h is the height of a month's header, which the days' headers
// stick under (it differs between phones and wider screens).
const txMonthHeadObserver = new ResizeObserver((entries) => {
  const h = entries.at(-1)?.target.offsetHeight;
  if (h) document.getElementById("tx-list")?.style.setProperty("--tx-month-h", `${h}px`);
});
function txObserveMonthHead() {
  txMonthHeadObserver.disconnect();
  const head = document.querySelector("#tx-list [data-tx-month-head]");
  if (head) txMonthHeadObserver.observe(head);
}
document.addEventListener("htmx:afterSettle", txObserveMonthHead);
txObserveMonthHead();

// Keep the keyboard focus on the same transaction across list re-renders.
let txRefocusId = null;
document.addEventListener("htmx:beforeSwap", () => {
  txRefocusId = document.activeElement?.closest?.("[data-tx][data-id]")?.dataset.id ?? null;
});
document.addEventListener("htmx:afterSettle", () => {
  if (!txRefocusId) return;
  // Only when the swap took the focus away (the row replaced), not when
  // something else took it since, e.g. the selection bar's picker search.
  const a = document.activeElement;
  if (a && a !== document.body && a.isConnected) {
    txRefocusId = null;
    return;
  }
  document.querySelector(`#tx-${txRefocusId} [data-tx-row]`)?.focus({ preventScroll: true });
  txRefocusId = null;
});

// txThen runs once the list re-rendered after an action (refocused),
// e.g. R looking for the next one to review.
let txThen = null;
document.addEventListener("htmx:afterSettle", () => {
  if (!txThen) return;
  const fn = txThen;
  txThen = null;
  // After every settle of the answer (out of band ones too).
  setTimeout(fn);
});

// txWindowDay is the day a return / warranty preset ("14d", "12m") ends on,
// from the form's purchase day (its scheduled_to, today when empty), as
// YYYY-MM-DD; a day the month lacks falls on its last (like
// models.ParseWindowValue).
function txWindowDay(form, spec) {
  const v = form?.elements.scheduled_to?.value || "";
  let y, m, d;
  if (/^\d{4}-\d{2}-\d{2}$/.test(v)) {
    [y, m, d] = v.split("-").map(Number);
  } else {
    const t = new Date();
    [y, m, d] = [t.getFullYear(), t.getMonth() + 1, t.getDate()];
  }
  const n = parseInt(spec, 10);
  let day;
  if (spec.endsWith("d")) {
    day = new Date(Date.UTC(y, m - 1, d + n));
  } else {
    const last = new Date(Date.UTC(y, m + n, 0)).getUTCDate();
    day = new Date(Date.UTC(y, m - 1 + n, Math.min(d, last)));
  }
  return day.toISOString().slice(0, 10);
}

// Quick add (views.QuickAddDrawer): a sentence read into transactions to
// review (handler.QuickAdd), typed or said.
document.addEventListener("alpine:init", () => {
  // quickAdd is the toast of the last quick add: what it added, the ids
  // Undo deletes (not the recurrent occurrences it paid) and Review.
  Alpine.store("quickAdd", {
    toast: null,
    timer: null,

    show({ created = 0, ids = [] }) {
      clearTimeout(this.timer);
      this.toast = { text: `Added ${created} to review`, ids };
      this.timer = setTimeout(() => (this.toast = null), 8000);
    },

    dismiss() {
      clearTimeout(this.timer);
      this.toast = null;
    },

    // hold keeps the toast while it's being swiped, release gives it its
    // time back.
    hold() {
      clearTimeout(this.timer);
    },
    release() {
      if (this.toast) this.timer = setTimeout(() => (this.toast = null), 4000);
    },

    // undo deletes what was added, through the delete's own undo when its
    // rows are in the list, else right away.
    async undo() {
      const ids = this.toast?.ids ?? [];
      clearTimeout(this.timer);
      this.toast = null;
      if (!ids.length) return;
      const want = new Set(ids);
      const rows = [...document.querySelectorAll("#tx-list [data-sel-ids], #tx-list [data-tx][data-id]")].filter((el) =>
        txRowIds(el).some((id) => want.has(id)),
      );
      const found = new Set(rows.flatMap(txRowIds));
      if (rows.length && ids.every((id) => found.has(id))) {
        Alpine.store("txs").removeMany(rows);
        return;
      }
      const { ok, error } = await txSend("POST", "/transactions/delete", { id: ids });
      Alpine.store("txSel").notify(ok ? `Deleted ${ids.length} ${ids.length === 1 ? "transaction" : "transactions"}` : error);
    },

    // review narrows the list to the ones to review, like the page's own
    // filters (txPage.filterBy), keeping the others set.
    review() {
      clearTimeout(this.timer);
      this.toast = null;
      closeTxDetails();
      Alpine.store("txSel").clear();
      const params = new URLSearchParams(location.search);
      params.delete("tx");
      params.set("status", "review");
      const url = `/transactions?${params}`;
      htmx
        .ajax("GET", url, { target: "#tx-body", swap: "innerHTML show:window:top" })
        .then(() => history.replaceState({ htmx: true }, "", url));
    },
  });

  Alpine.data("quickAddForm", () => ({
    text: "",
    error: "",
    // skipped is what the last quick add left out, with why.
    skipped: [],
    // past adds everything as past data (not moving the balances).
    past: false,
    // busy while the text is being read (the submit shows a spinner).
    busy: false,
    ...dictation(),

    init() {
      // focused when the drawer opens
      this.$watch("quickAddOpen", (open) => {
        if (open) this.$nextTick(() => this.$refs.text?.focus());
        else this.stopDictating();
      });
      this.onDone = (e) => this.done(e.detail ?? {});
      document.addEventListener("tx-quick-done", this.onDone);
    },

    destroy() {
      document.removeEventListener("tx-quick-done", this.onDone);
      this.stopDictating();
    },

    // submit sends the text on Enter (Shift+Enter is a new line).
    submit(e) {
      if (e.shiftKey || e.isComposing) return;
      e.preventDefault();
      if (this.busy) return;
      if (this.text.trim()) this.$root.requestSubmit();
    },

    // done keeps the text of what was left out (none: the drawer closes),
    // shows the toast and flashes the new rows.
    done(d) {
      this.skipped = d.skipped ?? [];
      this.text = this.skipped.map((s) => s.text).filter(Boolean).join(", ");
      Alpine.store("quickAdd").show(d);
      if (!this.skipped.length) {
        this.past = false;
        quickAddClose(this.$root);
      }
      // HX-Trigger fires before the list is swapped
      const ids = new Set(d.ids ?? []);
      const flash = () => {
        for (const el of document.querySelectorAll("#tx-list [data-tx][data-id]")) {
          if (ids.has(el.dataset.id)) el.classList.add("tx-flash");
        }
      };
      document.addEventListener("htmx:afterSettle", flash, { once: true });
    },

  }));

  // splitDescribe is the split panel's "Describe the split" box
  // (views.splitDescribe): Enter (or its button) sends the sentence,
  // Shift+Enter is a new line; the mic adds what's said.
  Alpine.data("splitDescribe", (text) => ({
    text: text ?? "",
    busy: false,
    ...dictation(),

    destroy() {
      this.stopDictating();
    },

    send(e) {
      if (e.shiftKey || e.isComposing) return;
      e.preventDefault();
      if (this.busy || !this.text.trim()) return;
      this.stopDictating();
      this.$refs.go.click();
    },
  }));
});

// dictation adds the speech recognition (where the browser has it) to an
// Alpine component with a text: dictate() appends what's said to it, a
// second call stops listening.
function dictation() {
  return {
    listening: false,
    canDictate: !!(window.SpeechRecognition || window.webkitSpeechRecognition),
    rec: null,

    dictate() {
      if (this.listening) return this.stopDictating();
      const SR = window.SpeechRecognition || window.webkitSpeechRecognition;
      if (!SR) return;
      const rec = new SR();
      rec.lang = document.documentElement.lang || navigator.language || "en";
      rec.interimResults = true;
      rec.continuous = false;
      const before = this.text.trim();
      rec.onresult = (e) => {
        const said = [...e.results].map((r) => r[0].transcript).join(" ").trim();
        this.text = [before, said].filter(Boolean).join(before && said ? ", " : "");
      };
      rec.onerror = (e) => {
        if (e.error === "not-allowed" || e.error === "service-not-allowed") this.canDictate = false;
      };
      rec.onend = () => {
        this.listening = false;
        this.rec = null;
      };
      this.rec = rec;
      this.listening = true;
      try {
        rec.start();
      } catch {
        this.listening = false;
        this.rec = null;
      }
    },

    stopDictating() {
      this.rec?.stop();
    },
  };
}

// quickAddClose closes the quick add's drawer (its text cleared before, so
// nothing is asked).
function quickAddClose(form) {
  const root = form.closest("[data-drawer]");
  if (root) Alpine.$data(root).close();
}

// Re-rendering the list after an action (the answer is the whole loaded list,
// handler.hxRetargetTxList, or it out of band) swaps only what changed:
// swapping and setting up every row held the page most of a second. Every
// element of a list the server sends is stamped (data-src) with a hash of its
// HTML as sent: a row (data-sel-top) or an element holding none ("l") of the
// whole of it, an element holding rows ("c") of its own tag, attributes and
// text, its children stamped in turn. The answer is then walked against the
// page: same stamps are left alone (with what Alpine did to them), different
// ones replaced; a container whose children no longer line up is replaced
// whole. Stamped before Alpine starts on a page load, so the stamps are of
// the server's HTML.
function txHash(s) {
  let h = 0x811c9dc5;
  for (let i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 0x01000193);
  return (h >>> 0).toString(36);
}

function txStamp(el) {
  if (el.matches("[data-sel-top]") || !el.querySelector("[data-sel-top]")) {
    el.dataset.src = (el.matches("[data-sel-top]") ? "r" : "l") + txHash(el.outerHTML);
    return;
  }
  let shell = el.tagName;
  for (const a of el.attributes) if (a.name !== "hx-swap-oob" && a.name !== "data-src") shell += ` ${a.name}=${a.value}`;
  for (const n of el.childNodes) if (n.nodeType === Node.TEXT_NODE) shell += n.data.trim();
  el.dataset.src = "c" + txHash(shell);
  for (const c of el.children) txStamp(c);
}

// txDiff lists the [page element, answer element] pairs to replace for d to
// be n, false when d itself must be (not lined up).
function txDiff(d, n, ops) {
  const ds = d.dataset.src;
  if (!ds || ds[0] !== "c" || ds !== n.dataset.src) return false;
  // Elements Alpine added (x-if, x-for) aren't stamped: not the server's.
  const dk = [...d.children].filter((c) => c.dataset.src);
  const nk = [...n.children];
  if (dk.length !== nk.length) return false;
  dk.forEach((c, i) => {
    const m = nk[i];
    if (c.dataset.src === m.dataset.src && c.dataset.src[0] !== "c") return;
    if (!txDiff(c, m, ops)) ops.push([c, m]);
  });
  return true;
}

if (document.getElementById("tx-list")) txStamp(document.getElementById("tx-list"));

document.addEventListener("htmx:beforeSwap", (e) => {
  const res = e.detail.serverResponse;
  if (!e.detail.shouldSwap || typeof res !== "string" || !res.includes("data-sel-top")) return;
  const tpl = document.createElement("template");
  tpl.innerHTML = res;
  // Stamped whatever is done with it (a page, the filters' tx-body, a chunk
  // loaded by scrolling): what the page will hold.
  for (const el of tpl.content.children) {
    if (el.matches("[data-sel-top]") || el.querySelector("[data-sel-top]")) txStamp(el);
  }
  const next = tpl.content.getElementById("tx-list");
  const cur = document.getElementById("tx-list");
  const main = e.detail.target?.id === "tx-list";
  const oob = next?.hasAttribute("hx-swap-oob");
  const ops = [];
  if (!next || !cur || !(main || oob) || (main && next.parentNode !== tpl.content) || !txDiff(cur, next, ops)) {
    e.detail.serverResponse = tpl.innerHTML;
    return;
  }
  next.remove();
  for (const [d, n] of ops) {
    d.replaceWith(n);
    htmx.process(n);
  }
  // The rest of the answer (balances out of band) as usual, into a sink
  // when the list was its target: swapped for a new one, so the settle
  // events (refocus, txThen, the selection) still reach the document.
  if (main) {
    const fresh = document.createElement("div");
    fresh.id = "tx-patch-sink";
    fresh.hidden = true;
    tpl.content.prepend(fresh);
    let sink = document.getElementById("tx-patch-sink");
    if (!sink) {
      sink = document.createElement("div");
      sink.id = "tx-patch-sink";
      sink.hidden = true;
      document.body.append(sink);
    }
    e.detail.target = sink;
  }
  e.detail.serverResponse = tpl.innerHTML;
});
