import htmx from 'htmx.org'

window.htmx = htmx
document.addEventListener('click', (event) => {
  const button = event.target.closest('#theme-toggle')
  if (button) button.setAttribute('aria-pressed', String(document.documentElement.classList.toggle('dark')))
})
