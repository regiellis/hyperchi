// Apply a saved theme before the first paint. With nothing saved the CSS
// follows prefers-color-scheme, and so it does when storage is unavailable.
document.documentElement.dataset.js = "";
try {
  const saved = localStorage.getItem("homelab-search-theme");
  if (saved === "light" || saved === "dark")
    document.documentElement.dataset.theme = saved;
} catch {
  /* Private windows can block storage. */
}
