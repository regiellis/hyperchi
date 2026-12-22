/* Only UI state lives here. Data, filtering, availability, and submissions are
   served by HyperChi. The one page animation stays in CSS. No frontend build required. */
HyperChi.registerComponent('careers', () => ({
  saved: [],
  init() { if (!Array.isArray(this.saved)) this.saved = []; },
  toggleSaved(slug) { this.saved = this.saved.includes(slug) ? this.saved.filter(item => item !== slug) : [...this.saved, slug]; },
  openSearch() {
    const dialog = document.getElementById('site-search');
    if (!dialog.open) dialog.showModal();
    dialog.querySelector('input[type="search"]').focus();
  },
  shortcut(event) {
    const typing = event.target.closest('input, textarea, select, [contenteditable="true"]');
    if (!typing && ((event.key.toLowerCase() === 'k' && (event.ctrlKey || event.metaKey)) || event.key === '/')) {
      event.preventDefault();
      this.openSearch();
    }
    if (event.key === 'Escape') document.querySelectorAll('.mega-menu[open], .mobile-nav[open]').forEach(menu => { menu.open = false; });
  },
  dismissMenus(event) {
    document.querySelectorAll('.mega-menu[open], .mobile-nav[open]').forEach(menu => {
      if (!menu.contains(event.target)) menu.open = false;
    });
  },
  searchKeys(event) {
    if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
    const dialog = document.getElementById('site-search');
    const links = [...dialog.querySelectorAll('#overlay-results a')];
    if (!links.length) return;
    event.preventDefault();
    const index = links.indexOf(document.activeElement);
    const next = event.key === 'ArrowDown' ? (index + 1) % links.length : (index <= 0 ? links.length - 1 : index - 1);
    links[next].focus();
  }
}));
HyperChi.start();

// Mark the header link for the page or section being read.
document.querySelectorAll('.site-header a').forEach(link => {
  if (location.pathname === link.pathname) link.setAttribute('aria-current', 'page');
  else if (link.pathname !== '/' && location.pathname.startsWith(`${link.pathname}/`)) link.setAttribute('aria-current', 'true');
});
// htmx transport failures have no server HTML to swap. HTTP validation and
// service-error responses are already rendered by the server (including 422).
document.addEventListener('htmx:error', event => {
  const scope = event.target.closest('form, dialog') || event.target.parentElement;
  const status = scope.querySelector('[data-network-status]');
  if (status) status.textContent = 'Could not reach the server. Please check your connection and try again.';
});
document.addEventListener('htmx:before:request', event => {
  const scope = event.target.closest('form, dialog') || event.target.parentElement;
  const status = scope.querySelector('[data-network-status]');
  if (status) status.textContent = '';
});

// Keep keyboard focus on the outcome after an in-place form submission.
document.addEventListener('htmx:after:swap', event => {
  const context = event.detail?.ctx;
  if (context?.request?.method?.toUpperCase() !== 'POST') return;
  const outcome = document.querySelector('.form-errors, .form-success');
  if (!outcome) return;
  outcome.focus({preventScroll: true});
  outcome.scrollIntoView({block: 'center'});
});
