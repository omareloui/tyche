// Transactions page: deleting with undo, swiping rows on touch screens,
// selecting rows to edit or delete them together, and keyboard shortcuts.
// Every action answers the whole list (HX-Retarget), so requests just need
// some target.

const SWIPE_PX = 90;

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
  // txs holds the deletes waiting out their undo delay (makeListDeletes),
  // answered with the whole list.
  Alpine.store(
    "txs",
    makeListDeletes({
      url: "/transactions/delete",
      target: "#tx-list",
      noun: ["transaction", "transactions"],
      stops: TX_STOPS,
      styleID: "tx-hidden",
    }),
  );

  // txSel is the rows selected to edit or delete together (makeListSel):
  // some rows, or all of the rows the filter matches, loaded or not (the
  // summary's count, sent as the filter and checked by the server).
  // Changing the filters clears it.
  const txSel = makeListSel({
    root: "#tx-list",
    noun: ["transaction", "transactions"],
    dels: "txs",
    deletable: "[data-sel-ids]",
    editURL: "/transactions/bulk-edit/form",
    pickURL: "/transactions/bulk-edit/pick",
    busy: ["/transactions/bulk-edit", "/transactions/delete"],
    hasMore: () => (document.getElementById("tx-until")?.dataset.until ?? "all") !== "all",
    total: () => Number(document.getElementById("tx-summary")?.dataset.total ?? 0),
    allValues: (total) => ({ ...Object.fromEntries(new URLSearchParams(location.search)), all: "1", expect: String(total) }),
  });
  const listRemove = txSel.remove;
  Alpine.store(
    "txSel",
    Object.assign(txSel, {
      // review marks the selected reviewed, or sends them back to review
      // when none of the loaded ones needs it, through the bulk edit (the
      // locked ones left out; bulk-done tells how many).
      review() {
        if (!this.count) return;
        const rows = this.all ? this.rows(true) : this.rows().filter((r) => this.sel[r.id]);
        this.reviewRows(rows, this.values());
      },

      // reviewRows marks rows reviewed (sent as values, their ids by
      // default), or back to review when none of them needs it.
      reviewRows(rows, values = { id: [...new Set(rows.flatMap(listRowIds))] }) {
        const needs = rows.some((r) => r.hasAttribute("data-review") || r.querySelector("[data-review]"));
        htmx.ajax("POST", "/transactions/bulk-edit", {
          target: "#drawer",
          swap: "innerHTML",
          values: { ...values, review: needs ? "reviewed" : "needs" },
        });
      },

      // remove deletes the selected rows with an undo; all of the filter's
      // (not all loaded) once confirmed.
      async remove() {
        if (!this.count) return;
        if (!this.all) return listRemove.call(this);
        const n = this.total;
        if (!(await askConfirm(`Delete all ${n} transactions matching the filters? This can't be undone.`, { label: "Delete", del: true })))
          return;
        const { ok, error } = await listSend("POST", "/transactions/delete", this.values());
        if (ok) this.clear();
        this.notify(ok ? `Deleted ${n} transactions` : error);
      },
    }),
  );

  // txTimeFilter is the time of day filter's range (views.txTimeFilter): a
  // preset sets both bounds, then submits the filters once.
  Alpine.data("txTimeFilter", () => ({
    presets: false,

    pick(from, to) {
      const f = this.$root.querySelector("[name=time_from]");
      const t = this.$root.querySelector("[name=time_to]");
      f.value = from;
      t.value = to;
      // Their time selects show them.
      for (const i of [f, t]) i.dispatchEvent(new Event("time-sync"));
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
        const combo = slot?.querySelector('[x-data="combobox"], [data-time-select]');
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
    ...listNav({
      sel: "txSel",
      dels: "txs",
      stops: TX_STOPS,
      shortcuts: "tx-shortcuts",
      deletable: "[data-sel-ids]",
      // ]m / [m and ]d / [d go between months (days) and the upcoming
      // sections; rim, dad… act on them.
      objects: { d: TX_DAYS, m: TX_MONTHS },
      operators: ["r"],
      prefixes: ["y", "c"],
      sticky: () => document.querySelector("[data-tx-month-head]")?.offsetHeight ?? 0,
    }),
    // reviewOnly shows the review strips, when filtering by status=review.
    reviewOnly: false,
    // quickAddOpen shows the quick add drawer (views.QuickAddDrawer).
    quickAddOpen: false,
    activeFilters: 0,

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
      const keys = ["kind", "account", "category", "counterparty", "goal", "item", "tag", "status", "source", "receipt", "note", "paid", "window", "for", "payback"];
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
    // onClick opens the details of the row clicked, unless on one of its
    // controls, selecting its text or ending a swipe.
    onClick(e) {
      const row = e.target.closest?.("[data-tx-row][data-details]");
      if (!row || e.target.closest(TX_ROW_CONTROLS) || getSelection()?.toString()) return;
      if (Date.now() - Number(row.parentElement.dataset.swipedAt ?? 0) < 500) return;
      this.openDetails(row.dataset.details);
    },

    // navBlocked keeps the keys off while the quick add or the details are
    // open (listNav.navOff).
    navBlocked() {
      return this.quickAddOpen || !!document.querySelector("[data-tx-details]");
    },

    // navKey is the page's own keys, before the lists' (listNav.baseKey).
    navKey(seq, { t, stop, sel, moves }) {
      // Edit forms are data-tx too, without an id.
      const row = t.closest?.("[data-tx][data-id]");
      const d = row?.dataset ?? {};
      // The focused row's owner: its transaction, or a transfer pair's
      // wrapper (no data-tx of its own).
      const owner = stop?.closest("[data-tx], [data-sel-ids]");
      switch (seq) {
        case "Enter":
          if (!t.matches?.("[data-tx-row][data-details]")) return false;
          this.openDetails(t.dataset.details);
          return true;
        case "a":
          if (!document.querySelector("[data-quick-add]")) return false;
          this.quickAddOpen = true;
          return true;
        case "s": {
          const scan = document.querySelector("[data-receipt-quick]");
          if (!scan) return false;
          scan.click();
          return true;
        }
        case "]r":
        case "[r":
          this.markJump(t);
          moves((f) => this.focusMatch(f, seq[0] === "]" ? 1 : -1, txRowNeedsReview));
          return "moved";
        case "]o":
        case "[o":
          this.markJump(t);
          moves((f) => this.focusMatch(f, seq[0] === "]" ? 1 : -1, txRowOverdue));
          return "moved";
        case "e":
          if (sel.on && sel.count) return undefined;
          if (!row) return false;
          this.openEdit(d.id);
          return true;
        case "f":
          if (!("scheduled" in d)) return false;
          this.act({ kind: "fulfill" }, row);
          return true;
        case "r":
          if (sel.on && sel.count) {
            sel.review();
            return true;
          }
          if (!row) return false;
          this.act({ kind: "review", verb: "review" in d ? "PUT" : "DELETE" }, row);
          return true;
        case "R":
          this.act({ kind: "reviewNext" }, row, t);
          return true;
        case ".":
          if (!txLastAction) return false;
          this.act(txLastAction, row, t);
          return true;
        case "cc":
        case "cp":
        case "ca":
        case "cd":
          // While selecting, for them all from the bar.
          if (sel.on && sel.count) {
            sel.pick(TX_PICK_KEYS[seq]);
            return true;
          }
          if (!stop) return false;
          this.pickInDetails(stop.dataset.details, TX_PICK_KEYS[seq]);
          return true;
        case "ct":
          // The details' only, no bulk pick.
          if (!stop) return false;
          this.pickInDetails(stop.dataset.details, TX_PICK_KEYS[seq]);
          return true;
        case "t":
          if (sel.on && sel.count) {
            sel.pick("tags");
            return true;
          }
          if (!stop) return false;
          this.tagInDetails(stop.dataset.details);
          return true;
        case "yy":
          if (!row) return false;
          this.duplicate(d.id);
          return true;
        case "J":
          // As vim joins lines: an imported one into one already there.
          if (!row || !("mergeable" in d)) return false;
          this.mergeInDetails(d.id);
          return true;
        case "u":
          return this.undo();
        case "gp":
        case "gc":
        case "ga": {
          const key = { gp: "counterparty", gc: "category", ga: "account" }[seq];
          const v = owner?.dataset[key];
          if (!v) return false;
          this.filterBy({ [key]: v });
          return true;
        }
        case "-": {
          const clear = document.querySelector("[data-tx-clear-filters]");
          if (!this.activeFilters || !clear) return false;
          clear.click();
          return true;
        }
        case "dd":
          if (!row) return false;
          this.focusRow(t, 1) || this.focusRow(t, -1);
          Alpine.store("txs").remove(row);
          return true;
        case "Delete":
        case "Backspace":
          if (sel.on) return undefined;
          if (!row) return false;
          this.focusRow(t, 1) || this.focusRow(t, -1);
          Alpine.store("txs").remove(row);
          return true;
      }
      return undefined;
    },

    // navObject reviews a day's / a month's rows (rid, ram…), back to review
    // when none needs it.
    navObject(op, rows) {
      if (op !== "r") return false;
      Alpine.store("txSel").reviewRows(rows);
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
      const pick = await listWaitFor(`#pick-tx-${field}-${CSS.escape(id)}`);
      // A chip, or the time pick's form holding its time select.
      if (pick?.matches("button")) pick.click();
      else {
        const ts = pick?.querySelector("[data-time-select]");
        if (ts) Alpine.$data(ts).show();
      }
    },

    // tagInDetails opens the transaction's details in its new tag input.
    async tagInDetails(id) {
      if (!id) return;
      await htmx.ajax("GET", txDetailsURL(id), { target: "#tx-details", swap: "innerHTML" });
      const input = await listWaitFor(`#txd-tags-${CSS.escape(id)} input[name=add]`);
      input?.focus();
    },

    // mergeInDetails opens the transaction's details in the picker of the
    // one to merge it into (views.ImportMergePicker), as the details'
    // "Merge into an existing one…" does, Back going to the details.
    async mergeInDetails(id) {
      await htmx.ajax("GET", txDetailsURL(id), { target: "#tx-details", swap: "innerHTML" });
      if (!(await listWaitFor("#txd-panel"))) return;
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
      if (this.undoDelete()) return true;
      const quick = Alpine.store("quickAdd");
      if (quick.toast?.ids?.length) {
        quick.undo();
        return true;
      }
      return false;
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
        const opening = (mode === "edit" && this.mode !== "edit") || mode === "split" || mode === "separate";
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

  // splitUnits are how many of an item's qty units each one had, the user
  // too (views.splitItemUnits): a step changes someone's, within what nobody
  // took yet (the rest, shared by the ones picked under it), and saves the
  // split.
  Alpine.data("splitUnits", (qty) => ({
    inputs() {
      return [...this.$root.querySelectorAll("input[data-id]")];
    },
    count(input) {
      return Number(input.value.split(":")[1]) || 0;
    },
    rest() {
      return qty - this.inputs().reduce((sum, i) => sum + this.count(i), 0);
    },
    step(btn, d) {
      const input = btn.closest("[data-units]").querySelector("input[data-id]");
      const n = this.count(input) + d;
      if (n < 0 || (d > 0 && this.rest() <= 0)) return;
      input.value = `${input.dataset.id}:${n}`;
      btn.closest("[data-units]").querySelector("[data-count]").textContent = n;
      this.refresh();
      input.dispatchEvent(new Event("change", { bubbles: true }));
    },
    // refresh dims the steps that can't be taken: − at 0, + with nothing
    // left, and shows the rest (before the answer re-renders them).
    refresh() {
      const left = this.rest();
      this.$root.querySelector("[data-rest]").textContent = left;
      this.$root.querySelector("[data-rest-group]").classList.toggle("hidden", left <= 0);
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
    openSubs: false,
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
      this.holdTimer = setTimeout(() => this.hold(), LIST_HOLD_MS);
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
      listDragSelect(sel, wrap, this.x0, this.y0);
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

// tx-open (an answer's HX-Trigger, e.g. a shared receipt attached to a
// transaction) opens the transaction's details.
document.addEventListener("tx-open", (e) => {
  const id = e.detail?.value;
  if (id && document.getElementById("tx-details")) {
    htmx.ajax("GET", txDetailsURL(id), { target: "#tx-details", swap: "innerHTML" });
  }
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

// The selection is cleared when the filters change, as the rows it had may
// be gone (listNav follows the list's re-renders otherwise).
document.addEventListener("htmx:afterRequest", (e) => {
  const cfg = e.detail.requestConfig;
  if (cfg?.verb !== "get" || cfg.path?.split("?")[0] !== "/transactions") return;
  window.Alpine?.store("txSel")?.clear();
});


// TX_STOPS are where j/k move the focus: the rows and the upcoming
// section's header.
const TX_STOPS = "[data-tx-row], [data-tx-stop]";

// txNeighbor is the shown row (or stop) after the one of el, else the one
// before, to give the focus to when el's goes.
function txNeighbor(el) {
  return listNeighbor(el, TX_STOPS);
}

// TX_PICK_KEYS are the quick picks (views.QuickPick*) cc / cp / ca / cd / ct
// open.
const TX_PICK_KEYS = { cc: "category", cp: "counterparty", ca: "account", cd: "date", ct: "time" };
// The list's groups ]m / [m and ]d / [d go between: months (days) and the
// upcoming sections.
const TX_MONTHS = "[data-tx-month], #tx-upcoming-later, #tx-upcoming";
const TX_DAYS = "[data-tx-day], #tx-upcoming-later, #tx-upcoming";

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
        listRowIds(el).some((id) => want.has(id)),
      );
      const found = new Set(rows.flatMap(listRowIds));
      if (rows.length && ids.every((id) => found.has(id))) {
        Alpine.store("txs").removeMany(rows);
        return;
      }
      const { ok, error } = await listSend("POST", "/transactions/delete", { id: ids });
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
// handler.hxRetargetTxList, or it out of band) swaps only what changed
// (patch.js): swapping and setting up every row held the page most of a
// second. A row (data-sel-top) or an element holding none is a leaf, stamped
// whole. Stamped before Alpine starts on a page load, so the stamps are of the
// server's HTML.
const txLeaf = (el) => el.matches("[data-sel-top]") || !el.querySelector("[data-sel-top]");
const txStamp = (el) => patchStamp(el, txLeaf);

if (document.getElementById("tx-list")) txStamp(document.getElementById("tx-list"));

// TX_UNIT_ATTRS are what makes a list unit one (views.txUnit), dropped
// before stamping it so its stamp is the page's element's.
const TX_UNIT_ATTRS = ["data-tx-unit", "data-tx-after", "hx-swap-oob"];

// txApplyUnits patches the list's out of band units (views.TxListUnits) of
// an answer into the page, in order: a gone one removes its element, one the
// page has is diffed into it, a new one goes after its data-tx-after
// element. One that can't be placed re-fetches the whole loaded list.
function txApplyUnits(tpl) {
  const units = [...tpl.content.children].filter((el) => el.hasAttribute("data-tx-unit"));
  if (!units.length) return;
  for (const u of units) u.remove();
  const list = document.getElementById("tx-list");
  if (!list) return;
  let fallback = false;
  for (const u of units) {
    const gone = u.hasAttribute("data-tx-gone");
    const after = u.getAttribute("data-tx-after");
    for (const a of TX_UNIT_ATTRS) u.removeAttribute(a);
    const cur = document.getElementById(u.id);
    if (gone) {
      cur?.remove();
      continue;
    }
    txStamp(u);
    if (cur) {
      // A leaf the same as the page's: nothing to do.
      if (cur.dataset.src === u.dataset.src && u.dataset.src[0] === "l") continue;
      const ops = [];
      if (!patchDiff(cur, u, ops)) ops.push([cur, u]);
      patchApply(ops);
      continue;
    }
    // Nothing to place it by (the depth, txUntil, of an empty list): no
    // part of the list to put back.
    if (!after) continue;
    const anchor = document.getElementById(after);
    if (!anchor || !list.contains(anchor)) {
      fallback = true;
      break;
    }
    anchor.after(u);
    htmx.process(u);
    htmx.trigger(u, "htmx:load");
  }
  if (fallback) htmx.ajax("GET", "/transactions/list", { target: "#tx-list", swap: "outerHTML" });
  txObserveMonthHead();
}

document.addEventListener("htmx:beforeSwap", (e) => {
  const res = e.detail.serverResponse;
  if (!e.detail.shouldSwap || typeof res !== "string") return;
  const units = res.includes("data-tx-unit");
  if (!units && !res.includes("data-sel-top")) return;
  const tpl = document.createElement("template");
  tpl.innerHTML = res;
  if (units) {
    txApplyUnits(tpl);
    e.detail.serverResponse = tpl.innerHTML;
  }
  // Stamped whatever is done with it (a page, the filters' tx-body, a chunk
  // loaded by scrolling): what the page will hold.
  // Details answered in place (data-patch) are patch.js' own.
  for (const el of tpl.content.children) {
    if (el.hasAttribute("data-patch")) continue;
    if (el.matches("[data-sel-top]") || el.querySelector("[data-sel-top]")) txStamp(el);
  }
  const next = tpl.content.getElementById("tx-list");
  const cur = document.getElementById("tx-list");
  const main = e.detail.target?.id === "tx-list";
  const oob = next?.hasAttribute("hx-swap-oob");
  const ops = [];
  if (!next || !cur || !(main || oob) || (main && next.parentNode !== tpl.content) || !patchDiff(cur, next, ops)) {
    e.detail.serverResponse = tpl.innerHTML;
    return;
  }
  next.remove();
  patchApply(ops);
  // The rest of the answer (balances out of band) as usual, into a sink
  // when the list was its target.
  if (main) patchSink(e, tpl);
  e.detail.serverResponse = tpl.innerHTML;
});
