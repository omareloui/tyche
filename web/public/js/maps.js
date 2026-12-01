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
// is.
function userLocation(ml, map, points) {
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

  return { stop };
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
          map = new ml.Map({
            container: box,
            style: MAP_STYLE,
            bounds: !restore && points.length > 1 ? bounds : undefined,
            fitBoundsOptions: { padding: 32, maxZoom: 16 },
            center: restore?.center ?? (points.length === 1 ? [points[0].lng, points[0].lat] : undefined),
            zoom: restore?.zoom ?? (points.length === 1 ? 15 : undefined),
            attributionControl: false,
            scrollZoom: false,
            dragRotate: false,
            pitchWithRotate: false,
            maxPitch: 0,
            renderWorldCopies: false,
          });
        } catch {
          return fail();
        }
        map.touchZoomRotate.disableRotation();
        map.keyboard.disableRotation();
        map.addControl(new ml.NavigationControl({ showCompass: false }), "top-left");
        map.addControl(creditControl(), "bottom-right");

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

        // Escape or the backdrop cancel moving a pin first, then close.
        const onKey = (e) => {
          if (e.key === "Escape") {
            e.stopPropagation();
            if (moving) moving();
            else this.collapse();
          }
        };
        el.addEventListener("click", (e) => {
          if (e.target !== el) return;
          if (moving) moving();
          else this.collapse();
        });
        close.addEventListener("click", () => this.collapse());
        document.addEventListener("keydown", onKey, true);
        overlay = { el, back, onKey, focus: document.activeElement };
        map.scrollZoom.enable();
        requestAnimationFrame(() => {
          map.resize();
          if (refit) fit(true);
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
          map.scrollZoom.disable();
          closePopups();
          requestAnimationFrame(() => {
            map?.resize();
            fit?.();
          });
        }
        o.focus?.focus?.({ preventScroll: true });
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
        if (overlay) {
          document.removeEventListener("keydown", overlay.onKey, true);
          overlay.el.remove();
          overlay = null;
        }
        located?.stop();
        resize?.disconnect();
        map?.remove();
        map = null;
        markers = [];
      },
    };
  });
});
