# Project structure

Studio works on a HyperChi project laid out like this:

```
main.go                 routes: app.Get("/path", func(c *hyperchi.Context) error { ... })
templates/
  layouts/base.tmpl     the page shell: <head>, header, footer, {{.content}}
  pages/*.tmpl          one {{define "name"}} per page
  components/*.tmpl     fragments and partials
static/
  css/*.css             plain CSS, served as written; tokens in :root
src/main.js             browser code: components registered with HyperChi.registerComponent
```

- A page is rendered by `c.View("name", data)`: the template named `name` inside the layout.
  The same template is returned alone for an htmx request.
- `get_context` says where the selected element comes from. When the app runs with source
  stamps (`HYPERCHI_STUDIO=1`), `selection.source` is exact: the template file, the line of
  the element's opening tag, and the lines around it. Edit there. Every element in
  `selection.html` also carries its own `data-hc-src="file:line"`; never copy that attribute
  into a template, the framework adds it at load time.
- Without stamps, `selection.templates` lists lines that mention the element's class. They
  are candidates: read the file and confirm before you edit.
- An element may carry `data-layer="Name"`: the name its layer was given in the studio. Keep
  it when you edit the tag, and move it with the element.
- One template line can render many elements (inside `{{range}}`, or a component used on
  several pages). A change there changes all of them.
- Template data arrives as `{{.field}}`. You can restyle and restructure around it, but the
  values themselves come from Go code.
- Stylesheets are linked with `{{asset "/static/css/app.css"}}`. A new stylesheet must be
  linked from the layout the same way; prefer adding to the existing file.
- Edits to CSS show on the canvas at once. Edits to templates show after the Go server
  reloads them: at once under `task dev:air`, after a restart under `task dev`.
- Never edit files under `dist/`, `node_modules/`, or `static/js/hyperchi-*.js`.
