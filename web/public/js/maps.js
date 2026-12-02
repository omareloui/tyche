// branchMap shows a merchant's branches (data-points: [{id, label, address,
// url, lat, lng, approx}]) on a MapLibre map in its x-ref="map", drawn with
// the app's own style (/styles/map-style.json, OpenFreeMap's vector tiles).
// A pin's popup moves it (drag it, saved on drop); startPlacing(id, label)
// places an unplaced branch where the map is tapped. Both PUT
// data-place-url<id>/coords and swap the answered map in. expand() shows the
// map full screen (as a receipt's image): its element moves to an overlay on
// the body, a drawer's transform would hold a fixed one in. MapLibre is only
// loaded the first time a map is shown.
const MAP_STYLE = "/styles/map-style.json";
let maplibreLoading = null;
// pendingView is the view of a map whose save is swapping it ({id, center,
// zoom, expanded}): its new one opens the same, expanded again if it was.
let pendingView = null;

function loadMapLibre() {
  if (window.maplibregl) return Promise.resolve(window.maplibregl);
  maplibreLoading ??= new Promise((resolve, reject) => {
    const css = document.createElement("link");
    css.rel = "stylesheet";
    css.href = "/styles/maplibre-gl.css";
    document.head.append(css);
    const js = document.createElement("script");
    js.src = "/js/vendor/maplibre-gl.lib.js";
    js.onload = () => resolve(window.maplibregl);
    js.onerror = () => {
      maplibreLoading = null;
      js.remove();
      reject(new Error("maplibre failed to load"));
    };
    document.head.append(js);
  });
  return maplibreLoading;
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

// control is a MapLibre control of buttons, grouped as the zoom ones.
function control(className, build) {
  let el = null;
  return {
    onAdd() {
      el = document.createElement("div");
      el.className = `maplibregl-ctrl maplibregl-ctrl-group ${className}`;
      build(el);
      return el;
    },
    onRemove() {
      el?.remove();
    },
  };
}

// ZOOM_BAR_MIN_HEIGHT is the map height (px) from which the zoom bar shows:
// a drawer's small map keeps the buttons only, its controls would overflow.
const ZOOM_BAR_MIN_HEIGHT = 320;

// zoomControl is the zoom buttons with a bar between them (drag or tap it to
// zoom, top zoomed in) that follows the map's zoom, however it changes. It
// stands in for MapLibre's NavigationControl.
function zoomControl(map) {
  return control("branch-zoom", (el) => {
    const button = (cls, label, step) => {
      const b = document.createElement("button");
      b.type = "button";
      b.className = cls;
      b.title = label;
      b.setAttribute("aria-label", label);
      b.innerHTML = '<span class="maplibregl-ctrl-icon" aria-hidden="true"></span>';
      b.addEventListener("click", (e) => map.zoomTo(map.getZoom() + step, {}, { originalEvent: e }));
      return b;
    };
    const zoomIn = button("maplibregl-ctrl-zoom-in", "Zoom in", 1);
    const zoomOut = button("maplibregl-ctrl-zoom-out", "Zoom out", -1);
    const bar = document.createElement("div");
    bar.className = "branch-zoom-bar";
    const range = document.createElement("input");
    range.type = "range";
    // The bar spans the useful zooms (a continent to a building), the
    // buttons and gestures reach the map's whole range.
    range.min = String(Math.max(map.getMinZoom(), 2));
    range.max = String(Math.min(map.getMaxZoom(), 20));
    range.step = "0.1";
    range.setAttribute("aria-label", "Zoom");
    range.addEventListener("input", () => map.jumpTo({ zoom: Number(range.value) }));
    bar.append(range);
    const sync = () => {
      const z = map.getZoom();
      range.value = String(z);
      range.setAttribute("aria-valuetext", `Zoom ${z.toFixed(1)}`);
      zoomIn.disabled = z >= map.getMaxZoom();
      zoomOut.disabled = z <= map.getMinZoom();
    };
    const fit = () => {
      bar.hidden = map.getContainer().clientHeight < ZOOM_BAR_MIN_HEIGHT;
    };
    map.on("zoom", sync);
    map.on("resize", fit);
    sync();
    fit();
    el.append(zoomIn, bar, zoomOut);
  });
}

// creditControl is the map data's credit (OpenFreeMap, OpenMapTiles,
// OpenStreetMap: their terms ask for one) folded behind an "i" button that
// toggles it, as OpenStreetMap's guidelines allow on small maps.
function creditControl() {
  let el = null;
  return {
    onAdd() {
      el = document.createElement("div");
      el.className = "maplibregl-ctrl branch-credit";
      const text = document.createElement("span");
      text.className = "branch-credit-text";
      text.id = `branch-credit-${Math.random().toString(36).slice(2)}`;
      text.innerHTML =
        '<a href="https://openfreemap.org" target="_blank" rel="noopener">OpenFreeMap</a> · <a href="https://www.openmaptiles.org/" target="_blank" rel="noopener">&copy; OpenMapTiles</a> · <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">&copy; OpenStreetMap</a>';
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "branch-credit-btn";
      btn.textContent = "i";
      btn.setAttribute("aria-label", "Map data credits");
      btn.setAttribute("aria-controls", text.id);
      btn.setAttribute("aria-expanded", "false");
      btn.addEventListener("click", (e) => {
        e.stopPropagation();
        const open = el.classList.toggle("open");
        btn.setAttribute("aria-expanded", String(open));
      });
      el.append(text, btn);
      return el;
    },
    onRemove() {
      el?.remove();
    },
  };
}

const LOCATE_ICON =
  '<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="3"/><circle cx="12" cy="12" r="8"/><path d="M12 2v2M12 20v2M2 12h2M20 12h2"/></svg>';

// formatDistance is meters as "350 m away" / "1.2 km away".
function formatDistance(m) {
  if (m < 1000) return `${Math.max(10, Math.round(m / 10) * 10)} m away`;
  return `${(m / 1000).toFixed(m < 10000 ? 1 : 0)} km away`;
}

// circle is a GeoJSON polygon of radius meters around center.
function circle(center, meters) {
  const ring = [];
  const lat = (center.lat * Math.PI) / 180;
  const dLat = meters / 111320;
  const dLng = meters / (111320 * Math.max(Math.cos(lat), 0.01));
  for (let i = 0; i <= 64; i++) {
    const a = (i / 64) * 2 * Math.PI;
    ring.push([center.lng + dLng * Math.cos(a), center.lat + dLat * Math.sin(a)]);
  }
  return { type: "Feature", geometry: { type: "Polygon", coordinates: [ring] }, properties: {} };
}

// userLocation shows where the user is (the browser's geolocation, never sent
// to the server) as a dot in its accuracy's ring, filling the popups'
// distances (points' distEl). Its button asks for the location (the
// browser's prompt only then) and centers on it and the nearest branch;
// where it's already allowed, the dot shows on its own, the map left as it
// is. hooks.onFix(here) follows the location, hooks.onError(message) its
// failures; start(center) asks for it from elsewhere (a button).
function userLocation(ml, map, points, hooks = {}) {
  let watch = null;
  let dot = null;
  let here = null;
  let acc = 0;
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
      const d = here.distanceTo(new ml.LngLat(p.lng, p.lat));
      if (!nearest || d < nearest.d) nearest = { p, d };
    }
    // The nearest branch with the user, unless it's a city away.
    if (nearest && nearest.d < 30000) {
      const b = new ml.LngLatBounds(here, here).extend([nearest.p.lng, nearest.p.lat]);
      map.fitBounds(b, { padding: 48, maxZoom: 16 });
    } else map.easeTo({ center: here, zoom: Math.max(map.getZoom(), 15) });
  };

  // drawRing draws the accuracy ring once the style is in (a source can't be
  // added before).
  const drawRing = () => {
    if (!here) return;
    if (!map.isStyleLoaded()) return map.once("idle", drawRing);
    const data = circle(here, acc);
    const src = map.getSource("branch-me");
    if (src) return src.setData(data);
    map.addSource("branch-me", { type: "geojson", data });
    map.addLayer({ id: "branch-me-fill", type: "fill", source: "branch-me", paint: { "fill-color": "#38bdf8", "fill-opacity": 0.12 } });
    map.addLayer({ id: "branch-me-line", type: "line", source: "branch-me", paint: { "line-color": "#38bdf8", "line-opacity": 0.4, "line-width": 1 } });
  };

  const stop = () => {
    if (watch !== null) navigator.geolocation.clearWatch(watch);
    watch = null;
  };

  const onFix = (pos) => {
    here = new ml.LngLat(pos.coords.longitude, pos.coords.latitude);
    acc = Math.min(pos.coords.accuracy || 0, 5000);
    if (!dot) {
      const el = document.createElement("div");
      el.className = "branch-me";
      el.title = "You";
      dot = new ml.Marker({ element: el }).setLngLat(here).addTo(map);
    } else dot.setLngLat(here);
    drawRing();
    for (const p of points) {
      p.distEl.textContent = formatDistance(here.distanceTo(new ml.LngLat(p.lng, p.lat)));
      p.distEl.hidden = false;
    }
    setState("on", "Show my location");
    hooks.onFix?.(here);
    if (center) {
      center = false;
      centerOn();
    }
  };

  const onError = (err) => {
    stop();
    if (err.code === 1) setState("denied", "Location blocked: allow it in the browser's site settings");
    else setState("error", "Couldn't find your location: try again");
    hooks.onError?.(btn.title);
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

  map.addControl(
    control("branch-locate", (el) => {
      btn = document.createElement("button");
      btn.type = "button";
      btn.innerHTML = LOCATE_ICON;
      setState("off", "Show my location");
      btn.addEventListener("click", () => start(true));
      el.append(btn);
    }),
    "top-left",
  );

  navigator.permissions
    ?.query({ name: "geolocation" })
    .then((st) => st.state === "granted" && start(false))
    .catch(() => {});

  return { stop, start };
}

// openOverlay shows the map's element (box) full screen: it moves to an
// overlay on the body (a drawer's transform would hold a fixed one in), a
// comment keeping its place. Escape and the backdrop call onDismiss, the ×
// onClose. Its close() puts the box back.
function openOverlay(box, onDismiss, onClose) {
  const back = document.createComment("map");
  box.replaceWith(back);
  const el = document.createElement("div");
  el.className = "branch-map-overlay";
  el.setAttribute("role", "dialog");
  el.setAttribute("aria-modal", "true");
  el.setAttribute("aria-label", box.getAttribute("aria-label") || "Map");
  const closeBtn = document.createElement("button");
  closeBtn.type = "button";
  closeBtn.className = "branch-map-close";
  closeBtn.setAttribute("aria-label", "Close the map");
  closeBtn.textContent = "×";
  box.classList.add("branch-map-full");
  el.append(box, closeBtn);
  document.body.append(el);

  const onKey = (e) => {
    if (e.key !== "Escape") return;
    e.stopPropagation();
    onDismiss();
  };
  el.addEventListener("click", (e) => e.target === el && onDismiss());
  closeBtn.addEventListener("click", onClose);
  document.addEventListener("keydown", onKey, true);
  const focus = document.activeElement;

  return {
    closeBtn,
    close(restoreFocus = true) {
      document.removeEventListener("keydown", onKey, true);
      box.classList.remove("branch-map-full");
      if (back.isConnected) back.replaceWith(box);
      el.remove();
      if (restoreFocus) focus?.focus?.({ preventScroll: true });
    },
  };
}

// newMap is a flat (no rotating, no tilting) map in box with the app's
// style, its zoom buttons and the data's credit; opts add to its options.
function newMap(ml, box, opts) {
  const map = new ml.Map({
    container: box,
    style: MAP_STYLE,
    fitBoundsOptions: { padding: 32, maxZoom: 16 },
    attributionControl: false,
    dragRotate: false,
    pitchWithRotate: false,
    maxPitch: 0,
    renderWorldCopies: false,
    ...opts,
  });
  map.touchZoomRotate.disableRotation();
  map.keyboard.disableRotation();
  map.addControl(zoomControl(map), "top-left");
  map.addControl(creditControl(), "bottom-right");
  return map;
}

// branchPin is a branch's pin: dashed when approximate, ringed while it can
// be dragged (.branch-pin-moving).
function branchPin(p) {
  const el = document.createElement("button");
  el.type = "button";
  el.className = p.approx ? "branch-pin branch-pin-approx" : "branch-pin";
  el.setAttribute("aria-label", p.label);
  return el;
}

document.addEventListener("alpine:init", () => {
  Alpine.data("branchMap", () => {
    // Kept out of Alpine's reactive state: a proxied map breaks.
    let map = null;
    let resize = null;
    let fit = null;
    let markers = [];
    // overlay is the full screen map's overlay, null when not expanded.
    let overlay = null;
    // box is the map's element (x-ref="map").
    let box = null;
    // located shows the user's location (userLocation).
    let located = null;
    // moving cancels the pin being moved, null when none.
    let moving = null;

    const closePopups = () => {
      for (const m of markers) if (m.getPopup()?.isOpen()) m.togglePopup();
    };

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
        const restore = pendingView?.id === this.$el.id ? pendingView : null;
        pendingView = null;
        const fail = () => {
          box.textContent = "Couldn't load the map.";
          box.classList.add("branch-map-error");
        };
        let ml;
        try {
          ml = await loadMapLibre();
        } catch {
          return fail();
        }
        if (!box.isConnected) return;

        const bounds = new ml.LngLatBounds();
        for (const p of points) bounds.extend([p.lng, p.lat]);
        fit = (animate = false) => {
          if (!map) return;
          if (points.length === 1) map.jumpTo({ center: [points[0].lng, points[0].lat], zoom: 15 });
          else map.fitBounds(bounds, { padding: 32, maxZoom: 16, animate });
        };

        try {
          map = newMap(ml, box, {
            bounds: !restore && points.length > 1 ? bounds : undefined,
            center: restore?.center ?? (points.length === 1 ? [points[0].lng, points[0].lat] : undefined),
            zoom: restore?.zoom ?? (points.length === 1 ? 15 : undefined),
            scrollZoom: false,
          });
        } catch {
          return fail();
        }

        markers = points.map((p) => {
          const el = branchPin(p);
          const marker = new ml.Marker({ element: el }).setLngLat([p.lng, p.lat]);
          // The label on hover, the popup on click.
          const tip = new ml.Popup({ closeButton: false, closeOnClick: false, offset: 14, className: "branch-tip" }).setText(p.label);
          el.addEventListener("mouseenter", () => {
            if (!marker.getPopup().isOpen()) tip.setLngLat(marker.getLngLat()).addTo(map);
          });
          el.addEventListener("mouseleave", () => tip.remove());
          el.addEventListener("click", () => tip.remove());
          const move = () => {
            moving?.();
            closePopups();
            const from = marker.getLngLat();
            const onDrop = () => {
              moving = null;
              marker.setDraggable(false);
              const at = marker.getLngLat();
              this.save(p.id, at.lat, at.lng);
            };
            // Clicking away (the map, the backdrop) or Escape cancels it.
            moving = () => {
              moving = null;
              marker.off("dragend", onDrop);
              marker.setDraggable(false).setLngLat(from);
              el.classList.remove("branch-pin-moving");
            };
            el.classList.add("branch-pin-moving");
            marker.setDraggable(true);
            marker.once("dragend", onDrop);
          };
          const popup = new ml.Popup({ closeButton: false, offset: 14, maxWidth: "240px" }).setDOMContent(branchPopup(p, move));
          return marker.setPopup(popup).addTo(map);
        });

        located = userLocation(ml, map, points);

        map.on("click", (e) => {
          if (moving) return moving();
          if (!this.placing) return;
          const id = this.placing.id;
          this.placing = null;
          this.save(id, e.lngLat.lat, e.lngLat.lng);
        });

        // The drawer animates open: size the map to its box once it settles.
        let first = true;
        resize = new ResizeObserver(() => {
          map?.resize();
          if (first) {
            first = false;
            if (!restore) fit();
          }
        });
        resize.observe(box);
        if (restore?.expanded) this.expand(false);
      },

      // expand shows the map full screen, fitting its pins unless refit is
      // false (reopened as it was).
      expand(refit = true) {
        if (!map || overlay) return;
        // Escape or the backdrop cancel moving a pin first, then close.
        overlay = openOverlay(
          box,
          () => (moving ? moving() : this.collapse()),
          () => this.collapse(),
        );
        map.scrollZoom.enable();
        requestAnimationFrame(() => {
          map.resize();
          if (refit) fit(true);
          overlay?.closeBtn.focus();
        });
      },

      collapse() {
        const o = overlay;
        if (!o) return;
        overlay = null;
        o.close();
        if (map) {
          map.scrollZoom.disable();
          closePopups();
          requestAnimationFrame(() => {
            map?.resize();
            fit?.();
          });
        }
      },

      startPlacing(id, label) {
        closePopups();
        this.placing = { id, label };
      },

      cancelPlacing() {
        this.placing = null;
      },

      // save PUTs where the branch is, its answer swapping the map in: kept
      // as it's seen (pendingView), expanded or not.
      save(id, lat, lng) {
        if (map) pendingView = { id: this.$el.id, center: map.getCenter().toArray(), zoom: map.getZoom(), expanded: !!overlay };
        htmx.ajax("PUT", `${this.$el.dataset.placeUrl}${encodeURIComponent(id)}/coords`, {
          source: this.$el,
          target: this.$el,
          swap: "outerHTML",
          values: { lat: lat.toFixed(6), lng: lng.toFixed(6) },
        });
      },

      destroy() {
        moving = null;
        overlay?.close(false);
        overlay = null;
        located?.stop();
        resize?.disconnect();
        map?.remove();
        map = null;
        markers = [];
      },
    };
  });
});

// CLUSTER_PX is how close (in pixels) pins are grouped into a cluster.
const CLUSTER_PX = 34;

// merchantPin is a merchant's branch pin: its brand icon (p.icon, the
// components.CounterpartyIcon style) or initial on its color, dashed when
// approximate.
function merchantPin(p) {
  const el = document.createElement("button");
  el.type = "button";
  el.className = p.approx ? "merchant-pin merchant-pin-approx" : "merchant-pin";
  el.setAttribute("aria-label", `${p.merchant} · ${p.label}`);
  const mark = document.createElement("span");
  if (p.icon) {
    mark.className = "merchant-pin-icon";
    mark.style.cssText = p.icon;
  } else {
    mark.className = "merchant-pin-initial";
    mark.style.cssText = p.fill;
    mark.style.color = p.light ? "#18181b" : "#fff";
    mark.textContent = p.initial;
  }
  el.append(mark);
  return el;
}

// merchantPopup is a merchant's branch popup, built from text nodes (user
// text); onDetails opens the merchant's details.
function merchantPopup(p, onDetails) {
  const el = document.createElement("div");
  el.className = "branch-popup";
  for (const text of [p.merchant, p.label, p.address]) {
    if (!text) continue;
    const line = document.createElement("p");
    line.textContent = text;
    el.append(line);
  }
  if (p.rating || p.price) {
    const rate = document.createElement("p");
    rate.className = "branch-popup-rating";
    if (p.rating) {
      const stars = document.createElement("span");
      stars.className = "branch-popup-stars";
      stars.textContent = "★".repeat(p.rating) + "☆".repeat(5 - p.rating);
      stars.setAttribute("aria-label", `${p.rating} of 5 stars`);
      rate.append(stars);
    }
    if (p.price) {
      const price = document.createElement("span");
      price.className = "branch-popup-price";
      price.textContent = "$".repeat(p.price);
      rate.append(price);
    }
    el.append(rate);
  }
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
  const details = document.createElement("button");
  details.type = "button";
  details.textContent = "Details";
  details.addEventListener("click", onDetails);
  actions.append(a, details);
  el.append(actions);
  return el;
}

// merchantsMap shows every active merchant's placed branches (data-points:
// [{id, merchant, label, address, url, lat, lng, approx, icon, fill,
// initial, light, labels, search, details}]) on one map, narrowed by q (the
// search) and labels (a pin matching any). A popup's Details opens the
// merchant's details drawer.
document.addEventListener("alpine:init", () => {
  Alpine.data("merchantsMap", () => {
    let map = null;
    let ml = null;
    let resize = null;
    let overlay = null;
    let box = null;
    // geo follows the user's location (userLocation), here is its last fix.
    let geo = null;
    let here = null;
    let points = [];
    // markers are the points' pins, in their order.
    let markers = [];
    // visible are the points matching the filters.
    let visible = [];
    // clusters are the pins of the points grouped (showMatching).
    let clusters = [];

    const closePopups = () => {
      for (const m of markers) if (m.getPopup()?.isOpen()) m.togglePopup();
    };

    const fit = (animate = false) => {
      if (!map || !visible.length) return;
      if (visible.length === 1) {
        const p = visible[0];
        if (animate) map.easeTo({ center: [p.lng, p.lat], zoom: 15 });
        else map.jumpTo({ center: [p.lng, p.lat], zoom: 15 });
        return;
      }
      const b = new ml.LngLatBounds();
      for (const p of visible) b.extend([p.lng, p.lat]);
      map.fitBounds(b, { padding: 48, maxZoom: 16, animate });
    };

    return {
      q: "",
      labels: [],
      total: 0,
      shown: 0,
      // The nearby list: located once the user's location is known,
      // nearbyCount the merchants it could show, nearbyLimit how many it does.
      located: false,
      locating: false,
      locError: "",
      nearbyCount: 0,
      nearbyLimit: 8,
      // nearbySort is "near" (by distance) or "rated" (best rated first,
      // within nearbyRadius meters, 0 any distance); remembered.
      nearbySort: "near",
      nearbyRadius: 5000,

      async init() {
        box = this.$refs.map;
        this.restoreNearby();
        try {
          points = JSON.parse(this.$el.dataset.points || "[]");
        } catch {
          points = [];
        }
        this.total = points.length;
        this.filter(this.q, this.labels);
        if (!box || !points.length) return;
        const fail = () => {
          box.textContent = "Couldn't load the map.";
          box.classList.add("branch-map-error");
        };
        try {
          ml = await loadMapLibre();
        } catch {
          return fail();
        }
        if (!box.isConnected) return;
        try {
          map = newMap(ml, box, { scrollZoom: true });
        } catch {
          return fail();
        }

        markers = points.map((p) => {
          const el = merchantPin(p);
          const marker = new ml.Marker({ element: el }).setLngLat([p.lng, p.lat]);
          const tip = new ml.Popup({ closeButton: false, closeOnClick: false, offset: 18, className: "branch-tip" }).setText(
            `${p.merchant} · ${p.label}`,
          );
          el.addEventListener("mouseenter", () => {
            if (!marker.getPopup().isOpen()) tip.setLngLat(marker.getLngLat()).addTo(map);
          });
          el.addEventListener("mouseleave", () => tip.remove());
          el.addEventListener("click", () => tip.remove());
          const details = () => {
            closePopups();
            this.collapse();
            htmx.ajax("GET", p.details, { target: "#drawer", swap: "innerHTML" });
          };
          const popup = new ml.Popup({ closeButton: false, offset: 18, maxWidth: "260px" }).setDOMContent(merchantPopup(p, details));
          return marker.setPopup(popup).addTo(map);
        });
        this.showMatching();
        map.on("zoomend", () => this.showMatching());

        geo = userLocation(ml, map, points, {
          onFix: (at) => {
            here = at;
            this.located = true;
            this.locating = false;
            this.locError = "";
            this.renderNearby();
          },
          onError: (msg) => {
            this.locating = false;
            if (!here) this.locError = msg;
          },
        });
        if (this.locating) geo.start(false);

        // Size the map to its box once laid out, fitting the pins the first
        // time.
        let first = true;
        resize = new ResizeObserver(() => {
          map?.resize();
          if (first) {
            first = false;
            fit();
          }
        });
        resize.observe(box);
      },

      toggleLabel(l) {
        this.labels = this.labels.includes(l) ? this.labels.filter((x) => x !== l) : [...this.labels, l];
      },

      // filter keeps the points matching the search and the labels, fitting
      // the map to them.
      filter(q, labels) {
        const words = q.trim().toLowerCase().split(/\s+/).filter(Boolean);
        visible = points.filter(
          (p) => words.every((w) => p.search.includes(w)) && (!labels.length || labels.some((l) => p.labels.includes(l))),
        );
        this.shown = visible.length;
        if (!map) return;
        fit(true);
        this.showMatching();
        this.renderNearby();
      },

      // showMatching shows the pins of the points kept, grouping the ones
      // too close to tell apart (on screen) into a cluster pin of their
      // count, which zooms in on them.
      showMatching() {
        if (!map) return;
        for (const c of clusters) c.remove();
        clusters = [];
        const keep = new Set(visible);
        const groups = [];
        markers.forEach((m, i) => {
          const p = points[i];
          if (!keep.has(p)) {
            if (m.getPopup()?.isOpen()) m.togglePopup();
            m.getElement().style.display = "none";
            return;
          }
          const at = map.project([p.lng, p.lat]);
          const g = groups.find((g) => Math.hypot(g.x - at.x, g.y - at.y) < CLUSTER_PX);
          if (g) g.members.push(i);
          else groups.push({ x: at.x, y: at.y, members: [i] });
        });
        for (const g of groups) {
          const solo = g.members.length === 1;
          for (const i of g.members) {
            const m = markers[i];
            if (!solo && m.getPopup()?.isOpen()) m.togglePopup();
            m.getElement().style.display = solo ? "" : "none";
          }
          if (solo) continue;
          const b = new ml.LngLatBounds();
          for (const i of g.members) b.extend([points[i].lng, points[i].lat]);
          const el = document.createElement("button");
          el.type = "button";
          el.className = "merchant-cluster";
          el.textContent = String(g.members.length);
          el.setAttribute("aria-label", `${g.members.length} branches: zoom in`);
          el.addEventListener("click", (e) => {
            e.stopPropagation();
            map.fitBounds(b, { padding: 64, maxZoom: Math.max(map.getZoom() + 2, 17) });
          });
          clusters.push(new ml.Marker({ element: el }).setLngLat(b.getCenter()).addTo(map));
        }
      },

      // locate asks for the user's location (the browser's prompt), for the
      // nearby list.
      locate() {
        this.locating = true;
        this.locError = "";
        geo?.start(false);
      },

      // renderNearby shows the merchants closest to the user, each by its
      // nearest branch kept by the filters, sorted by distance.
      renderNearby() {
        const list = this.$refs.nearby;
        if (!here || !list) return;
        const nearest = new Map();
        for (const p of visible) {
          const d = here.distanceTo(new ml.LngLat(p.lng, p.lat));
          const best = nearest.get(p.details);
          if (!best || d < best.d) nearest.set(p.details, { i: points.indexOf(p), d });
        }
        let sorted = [...nearest.values()];
        if (this.nearbySort === "rated") {
          // Unrated ones last, ties by distance.
          if (this.nearbyRadius) sorted = sorted.filter((n) => n.d <= this.nearbyRadius);
          sorted.sort((a, b) => (points[b.i].rating || 0) - (points[a.i].rating || 0) || a.d - b.d);
        } else sorted.sort((a, b) => a.d - b.d);
        this.nearbyCount = sorted.length;
        const rows = new Map([...list.children].map((li) => [Number(li.dataset.i), li]));
        for (const li of rows.values()) li.hidden = true;
        for (const { i, d } of sorted.slice(0, this.nearbyLimit)) {
          const li = rows.get(i);
          if (!li) continue;
          li.querySelector("[data-dist]").textContent = formatDistance(d);
          li.hidden = false;
          list.append(li);
        }
      },

      // setNearby changes the list's sort or radius, remembering it.
      setNearby(key, value) {
        if (key === "sort") this.nearbySort = value === "rated" ? "rated" : "near";
        else this.nearbyRadius = Number(value) || 0;
        this.nearbyLimit = 8;
        try {
          localStorage.setItem("merchantsNearby", JSON.stringify({ sort: this.nearbySort, radius: this.nearbyRadius }));
        } catch {}
        this.renderNearby();
      },

      // restoreNearby picks the remembered sort and radius back, checking
      // their pills.
      restoreNearby() {
        let saved = null;
        try {
          saved = JSON.parse(localStorage.getItem("merchantsNearby") || "null");
        } catch {}
        if (!saved) return;
        this.nearbySort = saved.sort === "rated" ? "rated" : "near";
        this.nearbyRadius = Number(saved.radius) || 0;
        const check = (name, value) => {
          const input = this.$el.querySelector(`input[name="${name}"][value="${value}"]`);
          if (input) input.checked = true;
        };
        check("nearby_sort", this.nearbySort);
        check("nearby_radius", this.nearbyRadius ? String(this.nearbyRadius) : "");
      },

      showMoreNearby() {
        this.nearbyLimit += 8;
        this.renderNearby();
      },

      // focusPoint flies the map to the point's pin and opens its popup.
      focusPoint(i) {
        const p = points[i];
        if (!map || !p) return;
        closePopups();
        box.scrollIntoView({ behavior: "smooth", block: "center" });
        map.once("moveend", () => {
          this.showMatching();
          const m = markers[i];
          if (m && !m.getPopup().isOpen()) m.togglePopup();
        });
        map.flyTo({ center: [p.lng, p.lat], zoom: Math.max(map.getZoom(), 16) });
      },

      expand() {
        if (!map || overlay) return;
        overlay = openOverlay(
          box,
          () => this.collapse(),
          () => this.collapse(),
        );
        requestAnimationFrame(() => {
          map.resize();
          fit(true);
          overlay?.closeBtn.focus();
        });
      },

      collapse() {
        const o = overlay;
        if (!o) return;
        overlay = null;
        o.close();
        closePopups();
        requestAnimationFrame(() => map?.resize());
      },

      destroy() {
        overlay?.close(false);
        overlay = null;
        geo?.stop();
        resize?.disconnect();
        map?.remove();
        map = null;
        markers = [];
        clusters = [];
      },
    };
  });
});
