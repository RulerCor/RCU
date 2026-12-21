const paths = {
  modules: '<path d="M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z"/>',
  deploy: '<path d="M12 3 2 8l10 5 10-5zM2 12l10 5 10-5M2 16l10 5 10-5"/>',
  events: '<path d="M3 12a9 9 0 1 0 2-6L2 9m0-6v6h6m4-2v5l4 2"/>',
  moon: '<path d="M20.6 15.1A9 9 0 0 1 8.9 3.4a9 9 0 1 0 11.7 11.7Z"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 1v3m0 16v3M1 12h3m16 0h3M4 4l2 2m12 12 2 2m0-16-2 2M6 18l-2 2"/>',
  pc: '<path d="M2 4h20v13H2zM8 21h8m-4-4v4"/>',
  arrow: '<path d="M4 12h16m-7-7 7 7-7 7"/>',
  upRight: '<path d="M5 19 19 5M6 5h13v13"/>',
  down: '<path d="m6 9 6 6 6-6"/>',
  right: '<path d="m9 5 7 7-7 7"/>',
  back: '<path d="m11 5-7 7 7 7M4 12h16"/>',
  add: '<path d="M4 12h16M12 4v16"/>',
  install: '<path d="M12 2v13m-5-5 5 5 5-5M3 15v6h18v-6"/>',
  upload: '<path d="M12 16V3M7 8l5-5 5 5M3 15v6h18v-6"/>',
  stop: '<path d="M5 5h14v14H5z" fill="currentColor"/>',
  start: '<path d="M6 4v16l14-8z" fill="currentColor"/>',
  check: '<path d="m3 12 6 6L21 6"/>',
  close: '<path d="m5 5 14 14M19 5 5 19"/>',
  copy: '<path d="M8 8h12v13H8zM4 16H3V3h12v1"/>',
  folder: '<path d="M2 5h7l2 2h11v13H2zM2 10h20"/>',
  refresh: '<path d="M20 10a8.2 8.2 0 0 0-14-4L3 9m0-6v6h6M4 14a8.2 8.2 0 0 0 14 4l3-3m0 6v-6h-6"/>',
  revert: '<path d="M3 10h11a6 6 0 0 1 0 12H9M9 4l-6 6 6 6"/>',
  info: '<circle cx="12" cy="12" r="9"/><path d="M12 10v7m0-10v1"/>',
  shield: '<path d="M12 2 3 5v6q0 6 9 11 9-5 9-11V5zM8 12l3 3 5-6"/>',
  remove: '<path d="M3 6h18m-12 0V3h6v3M5 6l1 15h12l1-15m-9-5v10m4-10v10"/>',
  settings: '<path d="M2 6h4m4 0h12M2 18h12m4 0h4M6 3h4v6H6zm8 12h4v6h-4z"/>',
  github:
    '<path fill="currentColor" stroke="none" d="M12 1a11 11 0 0 0-3.47 21.44c.55.1.75-.24.75-.53v-2c-3.07.67-3.72-1.3-3.72-1.3-.5-1.28-1.23-1.62-1.23-1.62-1-.69.08-.67.08-.67 1.1.08 1.68 1.14 1.68 1.14.98 1.68 2.57 1.2 3.2.92a2.34 2.34 0 0 1 .7-1.47c-2.46-.28-5.04-1.23-5.04-5.44 0-1.2.43-2.2 1.14-2.97-.12-.28-.49-1.4.1-2.93 0 0 .94-.3 3.03 1.13a10.8 10.8 0 0 1 5.51 0c2.1-1.43 3.02-1.13 3.02-1.13.61 1.53.24 2.65.13 2.93.71.77 1.13 1.77 1.13 2.97 0 4.23-2.6 5.15-5.05 5.43.39.34.75 1.01.75 2.04v2.97c0 .29.19.64.76.53A11 11 0 0 0 12 1Z"/>',
  rcfrp:
    '<path fill="currentColor" stroke="none" fill-rule="evenodd" d="M1 8 12 2l11 6v8l-11 6-11-6zm3 1v5.4l2 1V10l6-3 6 3v5.4l2-1V9l-8-4zm5 3v5l3 1.5 3-1.5v-5l-3-1.6z"/>',
  rcproxy: '<path stroke-width="3.2" d="M2 7h6l8 10h5M2 17h6l2-2.5m4-5L16 7h5M18 3l4 4-4 4m0 2 4 4-4 4"/>',
  rcremote:
    '<path stroke-width="2.6" d="M13 17H2V4h20v9M7 21h6m-3-4v4"/><path fill="currentColor" d="m13 10 9 7-4 .5-2 4z"/>',
}
export const icon = (id, size = 20) =>
  `<svg aria-hidden="true" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" stroke-linecap="round">${paths[id] || paths.modules}</svg>`
