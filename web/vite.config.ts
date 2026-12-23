import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { paraglideVitePlugin } from '@inlang/paraglide-js';
import tailwindcss from '@tailwindcss/vite';
import { defineConfig, loadEnv } from 'vite';

// In development Vite forwards the API to GO_ORIGIN, so the browser sees one origin like in production.
export default defineConfig(({ mode }) => {
	const { GO_ORIGIN = 'http://localhost:8090', COLLAB_ORIGIN = 'http://localhost:8091' } = loadEnv(mode, '.', ['GO_', 'COLLAB_']);
	return {
		plugins: [
			// Messages in messages/{en,id}.json compile to typed functions. The plugin modules that read them are
			// installed from npm at pinned versions (see project.inlang/settings.json), so a build needs no network.
			// The person's choice is kept in the browser; without one the browser's language decides.
			paraglideVitePlugin({
				project: './project.inlang',
				outdir: './src/lib/paraglide',
				strategy: ['localStorage', 'preferredLanguage', 'baseLocale'],
				emitTsDeclarations: true
			}),
			tailwindcss(),
			sveltekit({
				compilerOptions: {
					runes: ({ filename }) => (filename.split(/[/\\]/).includes('node_modules') ? undefined : true)
				},
				// The Go binary embeds build/ and answers every page path with index.html.
				adapter: adapter({ fallback: 'index.html', strict: true }),
				paths: { relative: false },
				// The shell's one inline script is allowed by its hash (written into index.html at build time); nothing else
				// may run. Style elements come from the app's own files only; style attributes stay open because the components set them. The API reference page
				// has its own, wider policy (see internal/server/docs.go). The live-editing connection is same-origin.
				csp: {
					mode: 'hash',
					directives: {
						'default-src': ['none'],
						'script-src': ['self'],
						'style-src': ['self'],
						'style-src-attr': ['unsafe-inline'],
						'img-src': ['self', 'data:', 'blob:'],
						'font-src': ['self'],
						'connect-src': ['self'],
						'manifest-src': ['self'],
						'base-uri': ['self'],
						'form-action': ['self'],
						'object-src': ['none']
					}
				}
			})
		],
		// /collab is the collaboration server (WebSocket); in production the proxy in front of the app routes it the same way.
		server: { proxy: { '^/(api|healthz)(/|\\?|$)': { target: GO_ORIGIN }, '^/collab': { target: COLLAB_ORIGIN, ws: true, rewrite: (path: string) => path.replace(/^\/collab/, '') } } }
	};
});
