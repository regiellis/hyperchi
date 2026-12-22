// Keyboard navigation and the theme toggle, as one HyperChi directives scope
// on <body>. Handlers are hc-on directives, so results swapped in by htmx need
// no rebinding: the keydown listener sits on <body> and reads the current DOM.
const THEME_KEY = "homelab-search-theme";

function isTyping(el) {
  return el instanceof HTMLElement &&
    (el.isContentEditable || el.matches("input, textarea, select"));
}

HyperChi.registerComponent("app", () => ({
  // Flips whatever is showing now, which may be the system's choice. The CSS
  // picks the button's words from the same state.
  toggleTheme() {
    const root = document.documentElement;
    const now = root.dataset.theme ??
      (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light");
    const next = now === "light" ? "dark" : "light";
    root.dataset.theme = next;
    try {
      localStorage.setItem(THEME_KEY, next);
    } catch {
      /* The choice still holds for this page. */
    }
  },

  results() {
    return Array.from(document.querySelectorAll("#main [data-result]"));
  },

  search() {
    return document.getElementById("q");
  },

  focusResult(list, index) {
    const target = list[Math.max(0, Math.min(index, list.length - 1))];
    if (!target) return;
    target.focus();
    target.scrollIntoView({ block: "nearest" });
  },

  // The entry level with this one in the nearest column to the left or right.
  // Entries are laid out down each column, so document order cannot say.
  across(from, direction) {
    const start = from.getBoundingClientRect();
    let best = null;
    let bestScore = Infinity;
    for (const el of this.results()) {
      const box = el.getBoundingClientRect();
      const dx = (box.left - start.left) * direction;
      if (dx < 40) continue;
      const score = dx * 4 + Math.abs(box.top - start.top);
      if (score < bestScore) [best, bestScore] = [el, score];
    }
    return best;
  },

  // "/" focuses search. j, k, and the arrow keys move between results. Enter in
  // the search box opens the first result once the results match what was
  // typed. Left and right cross the columns from a focused result. Escape
  // leaves the search box.
  onKey(event) {
    if (event.defaultPrevented || event.ctrlKey || event.metaKey || event.altKey) return;
    const target = event.target;
    const search = this.search();
    const inSearch = target === search;
    const onTab = target instanceof HTMLElement && target.matches("input[type=radio]");
    const typing = isTyping(target) && !onTab;
    if (onTab && event.key.startsWith("Arrow")) return; // arrows change the tab

    if (event.key === "/" && !typing) {
      event.preventDefault();
      search?.focus();
      search?.select();
      return;
    }
    if (event.key === "Escape" && inSearch) {
      search.blur();
      return;
    }
    if (typing && !inSearch) return; // leave the filters' own keys alone

    const list = this.results();
    if (list.length === 0) return;
    const at = list.indexOf(document.activeElement);
    const down = event.key === "ArrowDown" || (event.key === "j" && !typing);
    const up = event.key === "ArrowUp" || (event.key === "k" && !typing);

    if (down) {
      event.preventDefault();
      this.focusResult(list, at + 1);
    } else if (up) {
      event.preventDefault();
      if (at <= 0) search?.focus();
      else this.focusResult(list, at - 1);
    } else if (at >= 0 && (event.key === "ArrowLeft" || event.key === "ArrowRight")) {
      const beside = this.across(list[at], event.key === "ArrowRight" ? 1 : -1);
      if (!beside) return;
      event.preventDefault();
      this.focusResult([beside], 0);
    } else if (event.key === "Enter" && inSearch) {
      const shown = document.querySelector("#main [data-query]")?.dataset.query ?? null;
      if (shown !== null && shown === search.value.trim()) {
        event.preventDefault();
        list[0].click();
      }
    }
  },
}));

HyperChi.start();
