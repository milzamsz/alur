/// <reference types="@sveltejs/kit" />
/// <reference no-default-lib="true"/>
/// <reference lib="esnext" />
/// <reference lib="webworker" />
import { immutable, assets } from '$app/manifest';
import { version } from '$app/env';

// Makes the app installable and lets the shell open without a network. Only the app's own files are cached: the API,
// live editing and every other non-page path always go to the network, so no data is ever served stale from here.
const sw = self as unknown as ServiceWorkerGlobalScope;
const CACHE = `alur-shell-${version}`;
const SHELL = '/';
const ASSETS: string[] = [...immutable, ...assets].map((a) => '/' + a.path.replace(/^\//, '')).filter((p) => !p.endsWith('.map'));

sw.addEventListener('install', (event) => {
	event.waitUntil(
		caches
			.open(CACHE)
			.then((cache) => cache.addAll([SHELL, ...ASSETS]))
			.then(() => sw.skipWaiting())
	);
});

sw.addEventListener('activate', (event) => {
	event.waitUntil(
		caches
			.keys()
			.then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k))))
			.then(() => sw.clients.claim())
	);
});

const BYPASS = /^\/(api|collab|mcp|healthz|readyz|metrics|oauth|\.well-known)(\/|$)/;

sw.addEventListener('fetch', (event) => {
	const { request } = event;
	if (request.method !== 'GET') return;
	const url = new URL(request.url);
	if (url.origin !== sw.location.origin || BYPASS.test(url.pathname)) return;

	if (request.mode === 'navigate') {
		// Pages: the network first (index.html carries the current build), the cached shell when offline.
		event.respondWith(
			fetch(request).catch(async () => (await caches.match(SHELL)) ?? Response.error())
		);
		return;
	}
	if (ASSETS.includes(url.pathname)) {
		event.respondWith(caches.match(request).then((hit) => hit ?? fetch(request)));
	}
});
