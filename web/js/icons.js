"use strict";

const iconPaths = {
  overview: "M3 3h7v7H3z M14 3h7v7h-7z M3 14h7v7H3z M14 14h7v7h-7z",
  sites:
    "M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0 M2 12h20M12 2Q3 12 12 22Q21 12 12 2",
  nodes: "M3 4h18v6H3z M3 14h18v6H3z M6 7h1M6 17h1",
  accounts: "M6 18a4 4 0 1 1 0-8A6 6 0 0 1 17.8 9a4.5 4.5 0 0 1 0 9Z",
  settings: "M9 2h6v6H9zM2 16h6v6H2zM16 16h6v6h-6zM12 8v4M5 16v-4h14v4",
  security: "M12 22s8-4 8-11V5l-8-3-8 3v6c0 7 8 11 8 11zM9 12l2 2 4-4",
  plus: "M5 12h14M12 5v14",
  swap: "M3 8h17l-4-4M21 16H4l4 4",
  close: "M5 5l14 14M19 5 5 19",
  refresh:
    "M20 11a8 8 0 0 0-14-5L3 9m0-5v5h5m-4 4a8 8 0 0 0 14 5l3-3m0 5v-5h-5",
  right: "M9 6l6 6-6 6",
  clock: "M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20zM12 6v6l4 2",
  stack: "M2 8l10-5 10 5-10 5zM2 12l10 5 10-5M2 16l10 5 10-5",
  visitor: "M3 4h18v13H3zM12 17v4M8 21h8",
  more: "M4 12h.1M12 12h.1M20 12h.1",
  alert: "M12 3 2 21h20L12 3zM12 9v5M12 17h.1",
  check: "M4 12l5 5L20 6",
  help: "M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20zM9 9a3 3 0 0 1 6 0c0 2-3 2-3 4m0 4h.1",
  terminal: "M4 5l7 7-7 7M13 18h7",
};

function icon(name, size = 18) {
  return `<svg class="icon" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="${name === "more" ? 3 : 1.7}" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${iconPaths[name] || ""}"/></svg>`;
}
