// timeSelect is a custom time of day picker (see form.TimeSelect). The value
// (HH:MM) lives in a hidden input; setting one dispatches "change" on it so
// hx-trigger="change" keeps working, and a script setting it tells it with a
// "time-sync" event. The panel's hour, minute and am/pm wheels (scroll
// snapped, the centered cell picked: h, m) show the time, applied by "Set"
// or Enter; Escape or a click outside drop it. The hour and minute wheels
// loop (their cells three times over, scrolled back to the middle copy once
// they stop). Holding the minutes wheel switches it between every minute and
// 5 minute steps (remembered). max (minutes since midnight, inclusive, -1
// for none) dims and disables the later times; stopping on one goes back to
// the latest valid time. The panel is position: fixed, like the combobox's,
// so scrolling containers don't clip it.
document.addEventListener("alpine:init", () => {
  const pad = (n) => String(n).padStart(2, "0");
  // A cell's height (h-7, h-11 in the phones' sheet); the wheels show five,
  // the middle one picked, padded two cells each way.
  const ITEM = 28;
  const SHEET_ITEM = 44;
  // Phones (the drawers' breakpoint) get a bottom sheet.
  const isPhone = () => !matchMedia("(min-width: 40rem)").matches;
  const SWIPE_CLOSE = 80;
  const HOLD_MS = 450;
  const STEP_KEY = "timeSelectStep";
  const savedStep = () => {
    try {
      return localStorage.getItem(STEP_KEY) === "5" ? 5 : 1;
    } catch {
      return 1;
    }
  };

  // nowIn is the date (YYYY-MM-DD) and minute of the day it is in tz.
  const nowIn = (tz) => {
    let parts;
    try {
      parts = new Intl.DateTimeFormat("en-CA", {
        timeZone: tz || undefined,
        year: "numeric", month: "2-digit", day: "2-digit",
        hour: "2-digit", minute: "2-digit", hourCycle: "h23",
      }).formatToParts(new Date());
    } catch {
      return nowIn("");
    }
    const p = Object.fromEntries(parts.map((x) => [x.type, x.value]));
    return { day: `${p.year}-${p.month}-${p.day}`, minute: Number(p.hour) * 60 + Number(p.minute) };
  };

  Alpine.data("timeSelect", (max = -1, startOpen = false, nowDayInput = "", tz = "") => ({
    open: false,
    escaped: false,
    value: "",
    h: 12,
    m: 0,
    max,
    fixedMax: max,
    minStep: 1,
    sheet: false,
    panelStyle: "",
    hours: [12, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11],

    init() {
      this.sync();
      this.timers = {};
      this.onViewportChange = (ev) => {
        if (!this.open || this.$refs.panel.contains(ev.target)) return;
        // The sheet stays put at the bottom.
        if (this.sheet && ev.type === "scroll") return;
        if (ev.type === "scroll") {
          const r = this.$refs.button.getBoundingClientRect();
          if (r.bottom > 0 && r.top < window.innerHeight) return this.place();
        }
        this.close();
      };
      window.addEventListener("scroll", this.onViewportChange, true);
      window.addEventListener("resize", this.onViewportChange);
      if (startOpen) this.$nextTick(() => this.show());
    },
    destroy() {
      window.removeEventListener("scroll", this.onViewportChange, true);
      window.removeEventListener("resize", this.onViewportChange);
      this.endHold();
    },

    // sync reads the hidden input again (e.g. a preset set it).
    sync() {
      this.value = this.$refs.input.value;
    },

    label() {
      if (!this.value) return this.$refs.button.dataset.placeholder ?? "";
      const [h, m] = this.value.split(":").map(Number);
      return `${h % 12 || 12}:${pad(m)}${h < 12 ? "am" : "pm"}`;
    },

    minuteList() {
      return Array.from({ length: 60 / this.minStep }, (_, i) => i * this.minStep);
    },
    // loop is a looping wheel's cells: its values three times over.
    loop(values) {
      return [...values, ...values, ...values];
    },
    // values are a wheel's values, once.
    values(col) {
      if (col === "hours") return this.hours;
      if (col === "minutes") return this.minuteList();
      return [false, true];
    },
    looping(col) {
      return col !== "period";
    },

    hourOf(h12) {
      return (h12 % 12) + (this.h >= 12 ? 12 : 0);
    },
    over(minute) {
      return this.max >= 0 && minute > this.max;
    },
    hourDisabled(h12) {
      return this.over(this.hourOf(h12) * 60);
    },
    minuteDisabled(mm) {
      return this.over(this.h * 60 + mm);
    },
    periodDisabled(pm) {
      return pm && this.over(12 * 60);
    },
    valid() {
      return !this.over(this.h * 60 + this.m);
    },
    // latest is the latest valid minute of the day on the minutes' steps.
    latest() {
      return this.max - (this.max % this.minStep);
    },
    // clamp brings a time past max back to the latest valid one.
    clamp() {
      if (this.valid()) return false;
      const t = this.latest();
      this.h = Math.floor(t / 60);
      this.m = t % 60;
      return true;
    },

    // item is a cell's height now.
    item() {
      return this.sheet ? SHEET_ITEM : ITEM;
    },

    // index is the cell of col holding the current time, the copy closest to
    // the one centered now for a looping wheel.
    index(col) {
      const vals = this.values(col);
      let i;
      if (col === "hours") i = vals.indexOf(this.h % 12 || 12);
      else if (col === "minutes") i = Math.max(0, vals.indexOf(this.m));
      else return this.h >= 12 ? 1 : 0;
      const n = vals.length;
      const top = this.$refs[col]?.scrollTop ?? 0;
      // Not scrolled yet: the middle copy.
      if (top < this.item()) return n + i;
      const cur = Math.round(top / this.item());
      let best = n + i;
      for (const j of [i, n + i, 2 * n + i]) if (Math.abs(j - cur) < Math.abs(best - cur)) best = j;
      return best;
    },
    // reveal scrolls every wheel to the current time.
    reveal(instant = false) {
      this.$nextTick(() => {
        for (const col of ["hours", "minutes", "period"]) {
          const el = this.$refs[col];
          if (!el) continue;
          const top = this.index(col) * this.item();
          if (Math.abs(el.scrollTop - top) < 1) continue;
          el.scrollTo({ top, behavior: instant ? "instant" : "smooth" });
        }
      });
    },

    // apply sets the time from col's cell i (centered or clicked).
    take(col, i) {
      const vals = this.values(col);
      const n = vals.length;
      const v = vals[((i % n) + n) % n];
      if (col === "hours") this.h = (v % 12) + (this.h >= 12 ? 12 : 0);
      else if (col === "minutes") this.m = v;
      else this.h = (this.h % 12) + (v ? 12 : 0);
    },
    // onScroll follows the centered cell while col scrolls, then settles it
    // once it stops.
    onScroll(col) {
      if (!this.open) return;
      const el = this.$refs[col];
      this.take(col, Math.round(el.scrollTop / this.item()));
      clearTimeout(this.timers[col]);
      this.timers[col] = setTimeout(() => this.settle(col), 140);
    },
    // settle moves a looping wheel back to its middle copy (same cells, so
    // nothing moves), and a time out of range back to the latest valid one.
    settle(col) {
      const el = this.$refs[col];
      if (!el || !this.open) return;
      let i = Math.round(el.scrollTop / this.item());
      if (this.looping(col)) {
        const n = this.values(col).length;
        const j = n + (((i % n) + n) % n);
        if (j !== i) {
          el.scrollTo({ top: el.scrollTop + (j - i) * this.item(), behavior: "instant" });
          i = j;
        }
      }
      this.take(col, i);
      if (this.clamp()) this.reveal();
    },
    pickCell(col, i) {
      if (this.held) return;
      this.$refs[col].scrollTo({ top: i * this.item(), behavior: "smooth" });
    },

    // step moves the time by delta minutes (the arrows: one, page keys: an
    // hour), staying within the day and max.
    step(delta) {
      let t = this.h * 60 + this.m + delta;
      t = Math.max(0, Math.min(24 * 60 - 1, t));
      if (this.minStep === 5) t -= t % 5;
      if (this.over(t)) t = this.latest();
      this.h = Math.floor(t / 60);
      this.m = t % 60;
      this.reveal();
    },

    // Holding the minutes wheel (still) switches its steps.
    onHoldStart(e) {
      this.endHold();
      this.held = false;
      const x = e.clientX;
      const y = e.clientY;
      this.holdMove = (ev) => {
        if (Math.hypot(ev.clientX - x, ev.clientY - y) > 6) this.endHold();
      };
      this.holdEnd = () => {
        this.endHold();
        // The click a hold ends with mustn't pick a cell.
        setTimeout(() => (this.held = false));
      };
      window.addEventListener("pointermove", this.holdMove);
      window.addEventListener("pointerup", this.holdEnd);
      window.addEventListener("pointercancel", this.holdEnd);
      this.$refs.minutes.addEventListener("scroll", this.holdEnd, { once: true });
      this.holdTimer = setTimeout(() => {
        this.held = true;
        this.toggleMinStep();
      }, HOLD_MS);
    },
    endHold() {
      clearTimeout(this.holdTimer);
      if (this.holdMove) window.removeEventListener("pointermove", this.holdMove);
      if (this.holdEnd) {
        window.removeEventListener("pointerup", this.holdEnd);
        window.removeEventListener("pointercancel", this.holdEnd);
      }
    },
    toggleMinStep() {
      this.minStep = this.minStep === 5 ? 1 : 5;
      try {
        localStorage.setItem(STEP_KEY, String(this.minStep));
      } catch {}
      if (this.minStep === 5) {
        this.m = Math.min(55, Math.round(this.m / 5) * 5);
        this.clamp();
      }
      navigator.vibrate?.(10);
      // Its cells change: center the minute again once they're there.
      this.$nextTick(() => {
        this.$refs.minutes.scrollTo({ top: this.index("minutes") * this.item(), behavior: "instant" });
      });
    },

    toggle() {
      this.open ? this.close() : this.show();
    },
    // limit sets max for now: with nowDayInput, now while its day is today.
    limit() {
      if (!nowDayInput) return;
      const day = this.$root.closest("form")?.elements[nowDayInput]?.value;
      const now = nowIn(tz);
      this.max = day === now.day ? now.minute : -1;
    },
    show() {
      this.limit();
      let t;
      if (this.value) {
        const [h, m] = this.value.split(":").map(Number);
        t = h * 60 + m;
      } else {
        const now = new Date();
        t = now.getHours() * 60 + now.getMinutes();
      }
      // 5 minute steps unless the time is between them.
      this.minStep = savedStep();
      if (t % this.minStep) {
        if (this.value) this.minStep = 1;
        else t -= t % this.minStep;
      }
      if (this.over(t)) t = this.latest();
      this.h = Math.floor(t / 60);
      this.m = t % 60;
      this.sheet = isPhone();
      this.place();
      this.open = true;
      this.$nextTick(() => {
        this.$refs.panel.focus();
        // Once x-show shows it (scrolling a hidden wheel does nothing).
        requestAnimationFrame(() => this.reveal(true));
      });
    },
    close(refocus = true) {
      if (!this.open) return;
      this.open = false;
      if (refocus) this.$refs.button.focus();
      this.$root.dispatchEvent(new CustomEvent("time-closed", { bubbles: true }));
    },
    // Escape closes the panel alone: its keyup too is kept from what's
    // under it (the drawer closes on keyup).
    onEscape(e) {
      if (!this.open) return;
      e.preventDefault();
      e.stopPropagation();
      this.escaped = true;
      this.close();
    },
    onEscapeUp(e) {
      if (!this.open && !this.escaped) return;
      this.escaped = false;
      e.preventDefault();
    },

    set(v) {
      this.value = v;
      this.$refs.input.value = v;
      this.close();
      this.$refs.input.dispatchEvent(new Event("change", { bubbles: true }));
    },
    apply() {
      if (!this.valid()) return;
      const v = `${pad(this.h)}:${pad(this.m)}`;
      if (v === this.value) return this.close();
      this.set(v);
    },
    clear() {
      this.set("");
    },

    // Swiping the sheet down by its header closes it.
    swipeStart(e) {
      this.swipeY = e.touches[0].clientY;
      this.swipeDy = 0;
    },
    swipeMove(e) {
      if (this.swipeY == null) return;
      this.swipeDy = Math.max(0, e.touches[0].clientY - this.swipeY);
      this.$refs.panel.style.transform = `translateY(${this.swipeDy}px)`;
    },
    swipeEnd() {
      if (this.swipeY == null) return;
      const close = this.swipeDy > SWIPE_CLOSE;
      this.swipeY = null;
      const panel = this.$refs.panel;
      panel.style.transition = "transform 150ms ease-out";
      panel.style.transform = "";
      setTimeout(() => (panel.style.transition = ""), 160);
      if (close) this.close(false);
    },

    // place anchors the panel under the button, or above it when there's
    // no room below.
    place() {
      if (this.sheet) {
        this.panelStyle = "";
        return;
      }
      const r = this.$refs.button.getBoundingClientRect();
      const width = 176;
      const left = Math.max(8, Math.min(r.left, window.innerWidth - width - 8));
      const below = window.innerHeight - r.bottom;
      const vertical =
        below < 220 && r.top > below
          ? `bottom: ${window.innerHeight - r.top + 6}px`
          : `top: ${r.bottom + 6}px`;
      this.panelStyle = `position: fixed; left: ${left}px; ${vertical}`;
    },
  }));
});
