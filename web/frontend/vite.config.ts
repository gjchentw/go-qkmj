import { defineConfig } from 'vite';

function kittydFontsPlugin() {
  return {
    name: 'kittyd-embedded-fonts',
    transformIndexHtml: {
      order: 'post' as const,
      handler() {
        return [
          {
            tag: 'link',
            attrs: {
              rel: 'stylesheet',
              href: '/dist/fonts/sarasa-fixed-tc/regular/result.css',
            },
            injectTo: 'head' as const,
          },
          {
            tag: 'link',
            attrs: {
              rel: 'stylesheet',
              href: '/dist/fonts/sarasa-fixed-tc/bold/result.css',
            },
            injectTo: 'head' as const,
          },
        ];
      },
    },
  };
}

export default defineConfig({
  base: '/dist/',
  plugins: [kittydFontsPlugin()],
  build: {
    // Match tsconfig.json (ES2022) so logical assignment (||=) in @xterm/xterm is never downleveled.
    target: 'es2022',
    outDir: 'dist',
    emptyOutDir: true,
  },
});
