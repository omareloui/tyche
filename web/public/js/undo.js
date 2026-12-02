// Undoable requests, like deleting a transaction: an element with data-undo
// (the toast's text, e.g. Removed “UBER *TRIP”) holds its htmx request for
// UNDO_MS while a countdown toast (components.UndoToast of the "undos"
// store) offers to undo it. Meanwhile the elements of its data-undo-hide
// (their data-undo-key) are hidden, through re-renders too, until the
// request is answered (shown back if it fails).
//
// Removals of one section (the same data-undo-group, e.g. a merchant's SMS
// names) pile up in one toast, its countdown started again and its text
// counting them (data-undo-many, {n} the count: "Removed {n} SMS names");
// one of another section sends them first. They're sent one after the
// other, each once the one before is answered, as each changes what the
// next one's answer shows (and its part's saved list).
//
// A whole thing deleted from its details (data-undo-close) closes the
// drawer; its rows on the page (data-sel-ids holding the key, its id) hide
// like the data-undo-key ones.
//
// With its element gone (its drawer closed, its part re-rendered without
// it), htmx won't send one from it: it's sent from the re-rendered one (the
// same data-undo-hide), else to its target (the page's card) as it would
// have been, else with its answer swapping nothing but its out of band
// parts and headers. Leaving the page sends them right away, with fetch.
const UNDO_MS = 5000;
// UNDO_HEADER marks a held request being sent (not held once more).
const UNDO_HEADER = "X-Undo-Commit";
// UNDO_ANSWER_MS is how long sending waits for an answer before going on.
const UNDO_ANSWER_MS = 15000;
let undoSeq = 0;

document.addEventListener("alpine:init", () => {
  Alpine.store("undos", {
    // batch is the held requests: {group, text, many, items: [{issue, elt,
    // verb, path, values, key, target, swap}]}, null when none.
    batch: null,
    toast: null,
    left: 0,
    deadline: 0,
    timer: null,
    ticker: null,
    // hidden is the keys hidden: the held ones' and the ones being sent.
    hidden: new Set(),
    // sending chains the batches sent, each after the one before.
    sending: Promise.resolve(),

    get pending() {
      return this.batch?.items.length ?? 0;
    },

    hold(p, { text, group, many }) {
      if (this.batch && (!group || this.batch.group !== group)) this.commit();
      this.batch ??= { group, text, many, items: [] };
      this.batch.items.push(p);
      this.hide(p.key);
      clearTimeout(this.timer);
      this.timer = setTimeout(() => this.commit(), UNDO_MS);
      this.deadline = Date.now() + UNDO_MS;
      const tick = () => (this.left = Math.max(0, Math.ceil((this.deadline - Date.now()) / 1000)));
      tick();
      this.ticker ??= setInterval(tick, 200);
      const n = this.batch.items.length;
      const label = n === 1 ? this.batch.text : (this.batch.many || "{n} removed").replace("{n}", n);
      this.toast = { text: label, key: (this.toast?.key ?? 0) + 1 };
    },

    stop() {
      clearTimeout(this.timer);
      clearInterval(this.ticker);
      this.ticker = null;
      this.toast = null;
    },

    undo() {
      const items = this.batch?.items ?? [];
      this.stop();
      this.batch = null;
      for (const p of items) this.show(p.key);
    },

    commit() {
      const items = this.batch?.items ?? [];
      this.stop();
      this.batch = null;
      if (!items.length) return;
      this.sending = this.sending.then(async () => {
        for (const p of items) await this.sendOne(p);
      });
    },

    // sendOne sends a held request, resolving once it's answered.
    sendOne(p) {
      // Its element re-rendered meanwhile (another answer swapped its part):
      // sent from the new one, its answer swapped as usual.
      let elt = p.elt;
      if (!document.body.contains(elt) && p.key) {
        elt = document.querySelector(`[data-undo][data-undo-hide="${CSS.escape(p.key)}"]`);
      }
      const token = String(++undoSeq);
      const headers = { [UNDO_HEADER]: token };
      return new Promise((resolve) => {
        // Answered: beforeSwap fires on the target (still in the page, unlike
        // the element when its answer replaces it), afterRequest on the
        // element (failed with no swap).
        const ours = (d) => (elt && p.elt === elt ? (d.requestConfig?.elt ?? d.elt) === elt : d.requestConfig?.headers?.[UNDO_HEADER] === token);
        const done = (e) => {
          if (e && !ours(e.detail)) return;
          document.removeEventListener("htmx:beforeSwap", done);
          document.removeEventListener("htmx:afterRequest", done);
          clearTimeout(late);
          this.show(p.key);
          // After its swap, so the next is sent from what it rendered.
          setTimeout(resolve, 0);
        };
        const late = setTimeout(done, UNDO_ANSWER_MS);
        document.addEventListener("htmx:beforeSwap", done);
        document.addEventListener("htmx:afterRequest", done);
        const verb = p.verb.toUpperCase();
        if (elt && elt === p.elt && document.body.contains(elt)) p.issue(true);
        else if (elt && document.body.contains(elt)) htmx.ajax(verb, p.path, { source: elt, values: p.values, headers });
        else if (p.target && p.target !== document.body && document.body.contains(p.target)) {
          htmx.ajax(verb, p.path, { target: p.target, swap: p.swap || "innerHTML", values: p.values, headers });
        } else htmx.ajax(verb, p.path, { target: document.body, swap: "none", values: p.values, headers });
      });
    },

    // send sends a held request without htmx, its element gone.
    send(p, keepalive = false) {
      const params = new URLSearchParams(p.values);
      const verb = p.verb.toUpperCase();
      const inURL = verb === "GET" || verb === "DELETE";
      const url = inURL && params.size ? `${p.path}${p.path.includes("?") ? "&" : "?"}${params}` : p.path;
      return fetch(url, { method: verb, body: inURL ? undefined : params, keepalive, headers: { "HX-Request": "true" } }).catch(() => {});
    },

    // flush sends the held requests right away, when leaving the page: in
    // order while the page lives on (a boosted navigation), all at once when
    // it's unloading.
    flush(unloading = false) {
      const items = this.batch?.items ?? [];
      this.stop();
      this.batch = null;
      if (unloading) {
        for (const p of items) this.send(p, true);
        return;
      }
      this.sending = this.sending.then(async () => {
        for (const p of items) await this.send(p, true);
      });
    },

    hide(key) {
      if (!key) return;
      this.hidden.add(key);
      this.paint();
    },

    show(key) {
      if (!key) return;
      this.hidden.delete(key);
      this.paint();
    },

    paint() {
      let style = document.getElementById("undo-hidden");
      if (!style) {
        style = document.createElement("style");
        style.id = "undo-hidden";
        document.head.append(style);
      }
      style.textContent = [...this.hidden]
        .map((k) => `[data-undo-key="${CSS.escape(k)}"],[data-sel-ids~="${CSS.escape(k)}"]{display:none!important}`)
        .join("");
    },
  });
});

document.addEventListener("htmx:confirm", (e) => {
  const elt = e.detail.elt;
  const text = elt.dataset?.undo;
  if (!text || e.detail.question || e.detail.etc?.headers?.[UNDO_HEADER]) return;
  e.preventDefault();
  let vals = {};
  try {
    vals = JSON.parse(elt.getAttribute("hx-vals") || "{}");
  } catch {}
  Alpine.store("undos").hold(
    {
      issue: e.detail.issueRequest,
      elt,
      verb: e.detail.verb,
      path: e.detail.path,
      values: { ...htmx.values(elt), ...vals },
      key: elt.dataset.undoHide,
      target: e.detail.target,
      swap: elt.closest("[hx-swap]")?.getAttribute("hx-swap") ?? "",
    },
    { text, group: elt.dataset.undoGroup, many: elt.dataset.undoMany },
  );
  // Deleted from its details: the drawer closes (components.Drawer's
  // drawer-saved), its rows hide meanwhile.
  if ("undoClose" in elt.dataset) elt.closest("[data-drawer]")?.dispatchEvent(new CustomEvent("drawer-saved"));
});

window.addEventListener("pagehide", () => window.Alpine?.store("undos")?.flush(true));
document.addEventListener("htmx:beforeHistorySave", () => window.Alpine?.store("undos")?.flush());
