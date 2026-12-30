"use strict";

// The monitor's service worker exists so that the browser offers to install the page. It keeps the
// static shell only: the page, the manifest and the icons. It never sees the API or the event
// stream (it does not answer any request for them), so nothing authenticated is ever cached and
// what the page shows always comes from the monitor.
const VERSION = "__VERSION__"; // the monitor fills in its build, so a new build replaces the cache
const CACHE_PREFIX = "agent-bus-shell-";
const CACHE = CACHE_PREFIX + VERSION;
const SHELL = ["./", "manifest.webmanifest", "icons/icon-192.png", "icons/icon-512.png", "icons/icon-maskable-512.png", "icons/apple-touch-icon.png"];
const SHELL_PATHS = new Set(SHELL.map((path) => new URL(path, self.location).pathname));

self.addEventListener("install", (event) => {
  event.waitUntil(
    caches.open(CACHE)
      .then((cache) => cache.addAll(SHELL.map((path) => new Request(path, { cache: "reload" }))))
      .then(() => self.skipWaiting()));
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches.keys()
      .then((names) => Promise.all(names.filter((name) => name.startsWith(CACHE_PREFIX) && name !== CACHE).map((name) => caches.delete(name))))
      .then(() => self.clients.claim()));
});

// Network first: the cache answers only when the network does not, so an installed page that is
// offline still opens and then says that it is offline (its API calls fail) instead of showing old data.
self.addEventListener("fetch", (event) => {
  const url = new URL(event.request.url);
  if (event.request.method !== "GET" || url.origin !== self.location.origin || !SHELL_PATHS.has(url.pathname)) return;
  event.respondWith(fetch(event.request).catch(() => caches.match(url.pathname)));
});
