// branchMap shows a merchant's branches (data-points: [{id, label, address,
// url, lat, lng, approx}]) on a Leaflet map, in its x-ref="map". A pin's
// popup moves it (drag it, saved on drop); startPlacing(id, label) places an
// unplaced branch where the map is tapped. Both PUT data-place-url<id>/coords
// and swap the answered map in. expand() shows the map full screen (as a
// receipt's image): its element moves to an overlay on the body, a drawer's
// transform would hold a fixed one in. Leaflet is only loaded the first time
// a map is shown.
let leafletLoading = null;

function loadLeaflet() {
  if (window.L) return Promise.resolve(window.L);
  leafletLoading ??= new Promise((resolve, reject) => {
    const css = document.createElement("link");
    css.rel = "stylesheet";
    css.href = "/styles/leaflet.css";
    document.head.append(css);
    const js = document.createElement("script");
    js.src = "/js/vendor/leaflet.lib.js";
    js.onload = () => resolve(window.L);
    js.onerror = () => {
      leafletLoading = null;
      js.remove();
      reject(new Error("leaflet failed to load"));
    };
    document.head.append(js);
  });
  return leafletLoading;
}

// branchPopup is a pin's popup, built from text nodes (the labels are user
// text); onMove starts moving the pin.
function branchPopup(p, onMove) {
  const el = document.createElement("div");
  el.className = "branch-popup";
  const label = document.createElement("p");
  label.textContent = p.label;
  el.append(label);
  if (p.address) {
    const addr = document.createElement("p");
    addr.textContent = p.address;
    el.append(addr);
  }
  // Filled in by the user's location (userLocation).
  const dist = document.createElement("p");
  dist.className = "branch-popup-dist";
  dist.hidden = true;
  el.append(dist);
  p.distEl = dist;
  if (p.approx) {
    const note = document.createElement("p");
    note.className = "branch-popup-note";
    note.textContent = "Approximate position";
    el.append(note);
  }
  const actions = document.createElement("div");
  actions.className = "branch-popup-actions";
  const a = document.createElement("a");
  a.href = p.url;
  a.target = "_blank";
  a.rel = "noopener";
  a.textContent = "Open in Google Maps";
  const move = document.createElement("button");
  move.type = "button";
  move.textContent = "Move pin";
  move.addEventListener("click", onMove);
  actions.append(a, move);
  el.append(actions);
  return el;
}

// infoAttribution is OpenStreetMap's credit (its license asks for one) folded
// behind an "i" button, as its guidelines allow on small maps.
function infoAttribution(L) {
  const Info = L.Control.extend({
    options: { position: "bottomright" },
    onAdd() {
      const el = L.DomUtil.create("div", "branch-attribution");
      const btn = L.DomUtil.create("button", "branch-attribution-btn", el);
      btn.type = "button";
      btn.textContent = "i";
      btn.setAttribute("aria-label", "Map data credits");
      btn.setAttribute("aria-expanded", "false");
      const text = L.DomUtil.create("span", "branch-attribution-text", el);
      text.innerHTML =
        '&copy; <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">OpenStreetMap</a> · <a href="https://leafletjs.com" target="_blank" rel="noopener">Leaflet</a>';
      L.DomEvent.disableClickPropagation(el);
      L.DomEvent.on(btn, "click", () => {
        const open = el.classList.toggle("open");
        btn.setAttribute("aria-expanded", String(open));
      });
      return el;
    },
  });
  return new Info();
}

const LOCATE_ICON =
  '<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="3"/><circle cx="12" cy="12" r="8"/><path d="M12 2v2M12 20v2M2 12h2M20 12h2"/></svg>';

// formatDistance is meters as "350 m away" / "1.2 km away".
function formatDistance(m) {
  if (m < 1000) return `${Math.max(10, Math.round(m / 10) * 10)} m away`;
  return `${(m / 1000).toFixed(m < 10000 ? 1 : 0)} km away`;
}

// userLocation shows where the user is (the browser's geolocation, never sent
// to the server) as a dot with its accuracy, filling the popups' distances
// (points' distEl). Its button asks for the location (the browser's prompt
// only then) and centers on it and the nearest branch; where it's already
// allowed, the dot shows on its own, the map left as it is.
function userLocation(L, map, points) {
  let watch = null;
  let dot = null;
  let ring = null;
  let here = null;
  let center = false;
  let btn = null;

  const setState = (state, title) => {
    btn.dataset.state = state;
    btn.title = title;
    btn.setAttribute("aria-label", title);
  };

  const centerOn = () => {
    let nearest = null;
    for (const p of points) {
      const d = here.distanceTo([p.lat, p.lng]);
      if (!nearest || d < nearest.d) nearest = { p, d };
    }
    // The nearest branch with the user, unless it's a city away.
    if (nearest && nearest.d < 30000) map.fitBounds([here, [nearest.p.lat, nearest.p.lng]], { padding: [40, 40], maxZoom: 16 });
    else map.setView(here, Math.max(map.getZoom(), 15));
  };

  const stop = () => {
    if (watch !== null) navigator.geolocation.clearWatch(watch);
    watch = null;
  };

  const onFix = (pos) => {
    here = L.latLng(pos.coords.latitude, pos.coords.longitude);
    const acc = Math.min(pos.coords.accuracy || 0, 5000);
    if (!dot) {
      ring = L.circle(here, { radius: acc, className: "branch-me-ring", interactive: false }).addTo(map);
      dot = L.marker(here, {
        icon: L.divIcon({ className: "branch-me", iconSize: [16, 16], iconAnchor: [8, 8], tooltipAnchor: [0, -9] }),
        keyboard: false,
        zIndexOffset: -1000,
      })
        .bindTooltip("You", { direction: "top" })
        .addTo(map);
    } else {
      dot.setLatLng(here);
      ring.setLatLng(here).setRadius(acc);
    }
    for (const p of points) {
      p.distEl.textContent = formatDistance(here.distanceTo([p.lat, p.lng]));
      p.distEl.hidden = false;
    }
    setState("on", "Show my location");
    if (center) {
      center = false;
      centerOn();
    }
  };

  const onError = (err) => {
    stop();
    if (err.code === 1) setState("denied", "Location blocked: allow it in the browser's site settings");
    else setState("error", "Couldn't find your location: try again");
  };

  const start = (andCenter) => {
    center = andCenter;
    if (watch !== null) {
      if (here && center) {
        center = false;
        centerOn();
      }
      return;
    }
    if (!navigator.geolocation) return onError({ code: 0 });
    setState("busy", "Finding your location…");
    watch = navigator.geolocation.watchPosition(onFix, onError, { enableHighAccuracy: true, maximumAge: 30000, timeout: 20000 });
  };

  const Locate = L.Control.extend({
    options: { position: "topleft" },
    onAdd() {
      const bar = L.DomUtil.create("div", "leaflet-bar branch-locate");
      btn = L.DomUtil.create("button", "", bar);
      btn.type = "button";
      btn.innerHTML = LOCATE_ICON;
      setState("off", "Show my location");
      L.DomEvent.disableClickPropagation(bar);
      L.DomEvent.on(btn, "click", () => start(true));
      return bar;
    },
  });
  new Locate().addTo(map);

  navigator.permissions
    ?.query({ name: "geolocation" })
    .then((st) => st.state === "granted" && start(false))
    .catch(() => {});

  return { stop };
}

function branchIcon(L, approx, moving) {
  const cls = ["branch-pin", approx && "branch-pin-approx", moving && "branch-pin-moving"].filter(Boolean).join(" ");
  return L.divIcon({ className: cls, iconSize: [18, 18], iconAnchor: [9, 9], popupAnchor: [0, -10], tooltipAnchor: [0, -10] });
}

document.addEventListener("alpine:init", () => {
  Alpine.data("branchMap", () => {
    // Kept out of Alpine's reactive state: a proxied Leaflet map breaks.
    let map = null;
    let resize = null;
    let fit = null;
    // overlay is the full screen map's overlay, null when not expanded.
    let overlay = null;
    // box is the map's element (x-ref="map").
    let box = null;
    // located shows the user's location (userLocation).
    let located = null;
    return {
      // placing is the unplaced branch being placed ({id, label}), null when
      // none.
      placing: null,

      async init() {
        box = this.$refs.map;
        if (!box) return;
        let points;
        try {
          points = JSON.parse(this.$el.dataset.points || "[]");
        } catch {
          return;
        }
        if (!points.length) return;
        let L;
        try {
          L = await loadLeaflet();
        } catch {
          box.textContent = "Couldn't load the map.";
          box.classList.add("branch-map-error");
          return;
        }
        if (!box.isConnected) return;

        map = L.map(box, { scrollWheelZoom: false, zoomSnap: 0.5, attributionControl: false });
        // OpenStreetMap's own tiles (no key), darkened by .branch-map-tiles.
        L.tileLayer("https://tile.openstreetmap.org/{z}/{x}/{y}.png", {
          maxZoom: 19,
          className: "branch-map-tiles",
        }).addTo(map);
        infoAttribution(L).addTo(map);

        for (const p of points) {
          const marker = L.marker([p.lat, p.lng], { icon: branchIcon(L, p.approx, false), title: p.label });
          const move = () => {
            map.closePopup();
            marker.setIcon(branchIcon(L, p.approx, true));
            marker.dragging.enable();
            marker.once("dragend", () => {
              marker.dragging.disable();
              const at = marker.getLatLng();
              this.save(p.id, at.lat, at.lng);
            });
          };
          marker.bindPopup(branchPopup(p, move), { closeButton: false }).bindTooltip(p.label, { direction: "top" }).addTo(map);
        }

        located = userLocation(L, map, points);

        map.on("click", (e) => {
          if (!this.placing) return;
          const id = this.placing.id;
          this.placing = null;
          this.save(id, e.latlng.lat, e.latlng.lng);
        });

        const latlngs = points.map((p) => [p.lat, p.lng]);
        fit = () => {
          if (latlngs.length === 1) map.setView(latlngs[0], 15);
          else map.fitBounds(latlngs, { padding: [24, 24], maxZoom: 16 });
        };
        fit();

        // The drawer animates open: size the map to its box once it settles.
        let first = true;
        resize = new ResizeObserver(() => {
          map.invalidateSize();
          if (first) {
            first = false;
            fit();
          }
        });
        resize.observe(box);
      },

      expand() {
        if (!map || overlay) return;
        const back = document.createComment("branch-map");
        box.replaceWith(back);
        const el = document.createElement("div");
        el.className = "branch-map-overlay";
        el.setAttribute("role", "dialog");
        el.setAttribute("aria-modal", "true");
        el.setAttribute("aria-label", box.getAttribute("aria-label") || "Map");
        const close = document.createElement("button");
        close.type = "button";
        close.className = "branch-map-close";
        close.setAttribute("aria-label", "Close the map");
        close.textContent = "×";
        box.classList.add("branch-map-full");
        el.append(box, close);
        document.body.append(el);

        const onKey = (e) => {
          if (e.key === "Escape") {
            e.stopPropagation();
            this.collapse();
          }
        };
        el.addEventListener("click", (e) => {
          if (e.target === el) this.collapse();
        });
        close.addEventListener("click", () => this.collapse());
        document.addEventListener("keydown", onKey, true);
        overlay = { el, back, onKey, focus: document.activeElement };
        map.scrollWheelZoom.enable();
        requestAnimationFrame(() => {
          map.invalidateSize();
          fit();
          close.focus();
        });
      },

      collapse() {
        const o = overlay;
        if (!o) return;
        overlay = null;
        document.removeEventListener("keydown", o.onKey, true);
        box.classList.remove("branch-map-full");
        if (o.back.isConnected) o.back.replaceWith(box);
        o.el.remove();
        if (map) {
          map.scrollWheelZoom.disable();
          map.closePopup();
          requestAnimationFrame(() => {
            map?.invalidateSize();
            fit?.();
          });
        }
        o.focus?.focus?.({ preventScroll: true });
      },

      startPlacing(id, label) {
        map?.closePopup();
        this.placing = { id, label };
      },

      cancelPlacing() {
        this.placing = null;
      },

      save(id, lat, lng) {
        this.collapse();
        htmx.ajax("PUT", `${this.$el.dataset.placeUrl}${encodeURIComponent(id)}/coords`, {
          source: this.$el,
          target: this.$el,
          swap: "outerHTML",
          values: { lat: lat.toFixed(6), lng: lng.toFixed(6) },
        });
      },

      destroy() {
        if (overlay) {
          document.removeEventListener("keydown", overlay.onKey, true);
          overlay.el.remove();
          overlay = null;
        }
        located?.stop();
        resize?.disconnect();
        map?.remove();
        map = null;
      },
    };
  });
});
