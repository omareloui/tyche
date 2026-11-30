// Re-rendering a part of the page the server answers whole (the transactions
// list after an action, a details drawer after a change made in it) swaps
// only what changed: swapping all of it loses the scroll, the focus and what
// Alpine did, and sets everything up again. Every element of such an answer
// is stamped (data-src) with a hash of its HTML as sent: a leaf (isLeaf) of
// the whole of it ("l"), any other element ("c") of its own tag, attributes
// and text, its children stamped in turn. The answer is then walked against
// the page: same stamps are left alone (with what Alpine did to them),
// different ones replaced; a container whose children no longer line up is
// replaced whole. Stamped before the answer is swapped in, so the stamps are
// of the server's HTML.
function patchHash(s) {
  let h = 0x811c9dc5;
  for (let i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 0x01000193);
  return (h >>> 0).toString(36);
}

function patchStamp(el, isLeaf) {
  if (isLeaf(el)) {
    el.dataset.src = "l" + patchHash(el.outerHTML);
    return;
  }
  let shell = el.tagName;
  for (const a of el.attributes) if (a.name !== "hx-swap-oob" && a.name !== "data-src") shell += ` ${a.name}=${a.value}`;
  for (const n of el.childNodes) if (n.nodeType === Node.TEXT_NODE) shell += n.data.trim();
  el.dataset.src = "c" + patchHash(shell);
  for (const c of el.children) patchStamp(c, isLeaf);
}

// patchDiff lists the [page element, answer element] pairs to replace for d
// to be n, false when d itself must be (not lined up).
function patchDiff(d, n, ops) {
  const ds = d.dataset.src;
  if (!ds || ds[0] !== "c" || ds !== n.dataset.src) return false;
  // Elements Alpine added (x-if, x-for) aren't stamped: not the server's.
  const dk = [...d.children].filter((c) => c.dataset.src);
  const nk = [...n.children];
  if (dk.length !== nk.length) return false;
  dk.forEach((c, i) => {
    const m = nk[i];
    if (c.dataset.src === m.dataset.src && c.dataset.src[0] !== "c") return;
    if (!patchDiff(c, m, ops)) ops.push([c, m]);
  });
  return true;
}

// patchApply replaces the pairs patchDiff listed, set up as a swap would
// (htmx attributes, htmx:load), the focus kept on an element replaced by one
// with the same id.
function patchApply(ops) {
  const focused = document.activeElement;
  let refocus = null;
  for (const [d, n] of ops) {
    if (focused && focused.id && d.contains(focused)) refocus = focused.id;
    d.replaceWith(n);
    htmx.process(n);
    htmx.trigger(n, "htmx:load");
  }
  if (refocus) document.getElementById(refocus)?.focus({ preventScroll: true });
}

// patchSink makes what's left of an answer patched in place (its out of band
// parts) swap as usual, into a hidden sink instead of the target: swapped for
// a new one, so the settle events still reach the document.
function patchSink(e, tpl) {
  const fresh = document.createElement("div");
  fresh.id = "patch-sink";
  fresh.hidden = true;
  tpl.content.prepend(fresh);
  let sink = document.getElementById("patch-sink");
  if (!sink) {
    sink = document.createElement("div");
    sink.id = "patch-sink";
    sink.hidden = true;
    document.body.append(sink);
  }
  e.detail.target = sink;
}

// Details drawers (and the transaction details' panel) answered again in
// place carry data-patch, a key of what they show (e.g. cp:<id>): an answer
// with the key the target already holds is patched into it. Components
// (x-data) are leaves, replaced whole so they set up from fresh HTML, as are
// [data-patch-leaf] elements.
function patchLeaf(root) {
  return (el) => el.childElementCount === 0 || (el !== root && (el.hasAttribute("x-data") || el.hasAttribute("data-patch-leaf")));
}

document.addEventListener("htmx:beforeSwap", (e) => {
  const res = e.detail.serverResponse;
  if (!e.detail.shouldSwap || typeof res !== "string" || !res.includes("data-patch")) return;
  const tpl = document.createElement("template");
  tpl.innerHTML = res;
  // The outermost ones, also within what's swapped (the transaction details'
  // panel in its drawer). Stamped whatever is done with them: what the page
  // will hold.
  const roots = [...tpl.content.querySelectorAll("[data-patch]")].filter((el) => !el.parentElement?.closest("[data-patch]"));
  if (!roots.length) return;
  for (const el of roots) patchStamp(el, patchLeaf(el));
  const main = [...tpl.content.children].filter((el) => !el.hasAttribute("hx-swap-oob"));
  const next = main.length === 1 && main[0].hasAttribute("data-patch") ? main[0] : null;
  const target = e.detail.target;
  const cur = next && target && [...target.children].find((el) => el.hasAttribute("data-patch"));
  const ops = [];
  if (!cur || cur.dataset.patch !== next.dataset.patch || target.childElementCount !== 1 || !patchDiff(cur, next, ops)) {
    e.detail.serverResponse = tpl.innerHTML;
    return;
  }
  // Not next.remove(): a form's controls shadow its properties (the split
  // panel's name="remove" button).
  next.parentNode.removeChild(next);
  patchApply(ops);
  patchSink(e, tpl);
  e.detail.serverResponse = tpl.innerHTML;
});
