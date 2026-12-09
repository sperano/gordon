import { svelte } from '@sveltejs/vite-plugin-svelte';
import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vitest/config';

// The build lands where the Go package embeds it (internal/web, go:embed
// all:dist); scripts/keep-dist.mjs puts back the placeholder the empty
// output directory loses, so a Go build without Node still compiles.
const outDir = fileURLToPath(new URL('../internal/web/dist', import.meta.url));

export default defineConfig({
	plugins: [svelte()],
	build: {
		outDir,
		emptyOutDir: true,
		// Gordon's handler caches every file under assets/ for a year: the
		// names carry a content hash.
		assetsDir: 'assets'
	},
	resolve: process.env.VITEST ? { conditions: ['browser'] } : undefined,
	test: {
		environment: 'jsdom',
		// Times show in the reader's time zone: the tests read them in UTC.
		env: { TZ: 'UTC' },
		// Unmounts each test's components after it; stands in for the observers jsdom lacks.
		setupFiles: ['@testing-library/svelte/vitest', 'src/test-setup.ts'],
		include: ['src/**/*.test.ts', 'scripts/**/*.test.ts']
	}
});
