# Vendored libraries

The UI has no build step, so third-party code is copied here as-is.

- `elk.bundled.js`: [elkjs](https://github.com/kieler/elkjs) 0.12.2 (the
  Eclipse Layout Kernel compiled to JavaScript), from the npm package
  `elkjs`, file `lib/elk.bundled.js`. License: EPL-2.0 (see
  `elk-LICENSE.md`). Used for automatic graph layout (Space / the Tidy
  button). To update: `npm pack elkjs`, copy `package/lib/elk.bundled.js`
  and `package/LICENSE.md` here, and update the version above.
