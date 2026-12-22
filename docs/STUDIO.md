# HyperChi Studio

`hyperchi studio` is an optional design tool for a HyperChi app in development. It connects to an
app you start separately, shows it on a live canvas, writes edits to project files, and runs a
coding agent with design tools and a design guide.

## Start it

```sh
HYPERCHI_STUDIO=1 task dev   # the app on :8080, with source stamps (see below)
hyperchi studio              # in the project directory, in a second terminal
```

Studio prints a new local editor URL on each start. Opening it sets an HttpOnly session cookie. Restarting Studio revokes that process’s editor links, cookies, and MCP credentials.

To send a design to another device, start with `hyperchi studio --share`. In Select mode, choose a frame and press **Share preview**. Studio renders that page, width, and theme as a PNG in a fresh browser profile. It shows a one-use HTTPS link and the SHA-256 fingerprint of its temporary certificate. Verify the fingerprint on the receiving device before accepting the certificate. The device can view that snapshot for ten minutes. Publishing a new snapshot immediately replaces the previous one and revokes its link and cookie. The viewer needs network access to the displayed private or link-local IPv4 address. Rendering requires Chrome or Chromium.

| Flag | Default | Meaning |
| --- | --- | --- |
| `--app` | `http://127.0.0.1:8080` | the running app to design |
| `--port`, `-p` | `8090` | first port to try; the next free one is used |
| `--host` | `127.0.0.1` | loopback editor address |
| `--share` | off | enable the separate TLS listener for snapshots |
| `--agent` | `claude` | default agent: `claude` or `codex` |
| `--model` | the agent's own | model passed to the agent |
| `--use-api-key` | off | let the agent bill `ANTHROPIC_API_KEY` or `OPENAI_API_KEY` |

## What a project needs

- Plain CSS files under `static/`, served at the same path (`/static/css/app.css`), not
  bundled. Files ending `.min.css` are ignored.
- Design tokens as custom properties in a `:root` rule. Theme overrides are their own scope:
  `:root.dark`, `:root[data-theme="light"]`.
- Go templates under `templates/`.

A project from `hyperchi new` has this shape. One created with `--tailwind` loads a bundled
stylesheet, so the studio can show it but cannot map its rules back to a file.

## Source stamps

With `HYPERCHI_STUDIO=1` in the app's environment, a development build marks every element a
template writes with the file and line of its opening tag:

```html
<a data-hc-src="templates/pages/index.tmpl:32" class="topic-card" href="/docs/directives">
```

The studio reads the attribute, so the inspector and the agent get the exact template line of
the selected element, with the lines around it. Without stamps the studio searches the
templates for the element's class and lists candidates marked with a question mark.

- Stamps are opt-in and development-only: `Config.Development.SourceStamps`, which `FromEnv`
  sets from `HYPERCHI_STUDIO=1`. Production never writes them.
- The same switch makes the app re-read its templates when a file under the loaded pattern
  changes, is added, or is removed, so an edit made in the studio or by its agent shows on
  the next request with no restart. A set that does not parse is logged and the last good
  one keeps serving.
- They cover templates loaded with `LoadTemplates` and `LoadTemplatesFS`.
- Document metadata (`head`, `meta`, `link`, `script`, `style`, `title`) is not stamped, and
  an `svg` is stamped once, not per shape.
- One template line can render many elements: a tag inside `{{range}}`, or a component used
  on several pages. They share a stamp, and an edit there changes all of them.
- A framework older than the one that added stamps ignores the variable; the studio then
  falls back to the class search.

## The page

The page is laid out as a design tool, and speaks in its terms. A rule in a stylesheet is a
*style* named after its class ("Topic card"), an element is a *layer*, and a custom property
is a color, type, or radius style. Selectors, properties, and file names are on the Code tab.

- **Canvas.** Live frames of the app at 1280, 768, and 390 pixels. A frame is as tall as its
  page, so `vh` units (with `svh`, `lvh`, `dvh`, and the others that follow the height) are
  drawn for a window 800, 1024, or 844 pixels tall. Your files keep the units you wrote. Height
  media queries and stylesheets from another origin still see the full frame. Select picks a layer and
  shows its name and size; Preview uses the page as a visitor would. The theme buttons put a
  theme on every frame. Drag empty canvas, use **Hand**, or hold Space to pan freely in any
  direction. The wheel and trackpad pan, and Ctrl or Command with the wheel zooms around the
  pointer. Use **Fit** to bring all visible frames back into view across the canvas width.
  The canvas palette has Select (**V**), Hand (**H**), Preview (**P**), and Undo. With the
  canvas focused, **0** fits the frames and the arrow keys pan. Escape returns from Preview
  to Select. The header buttons show or hide the Layers and Inspector panels.
  - **Drag to move.** Select a layer and drag the grip beside its name. A line shows where the
    layer goes before or after its target, and an outline shows when it goes inside a
    container. In a horizontal flex layout the drop edges are on the left and right. Press
    Escape to cancel or use Undo after dropping. Canvas moves use the same source stamps and
    template rules as the Layers panel.
  - **Drag to size.** The selection has knobs on its right edge, bottom edge, and corner.
    Dragging one sets the width, the height, or both on the style being edited.
  - **Drag to space.** A solid bar inside each edge sets that side's padding, and a hollow
    bar outside it sets that side's margin; hold Shift to set the opposite side to match. On
    a flex or grid layer, a bar in the first gap sets the gap. A drag snaps to an eighth of
    a rem; hold Alt for exact pixels. A style already written in pixels stays in pixels.
  - **Double-click to edit text.** A layer that holds only text becomes editable in place;
    in a layer that also holds other layers, the run of text under the pointer does. Enter
    saves it to the template, Escape cancels. This needs source stamps, and works only for
    text written in the template: text that comes from data (`{{.title}}`) is refused.
  - While a handle is dragged, the tag says what is being set and, when the style is
    shared, how many layers it changes ("Padding top 2rem, all 4 Topic card layers").
- **Layers** (left). The page as a tree, named from classes and tags. Hovering a row
  outlines the layer in every frame; clicking selects it.
  - Drag a row onto another to move the layer: the top or bottom edge of the row places it
    before or after that layer, the middle moves it inside. The block is re-indented to its
    new depth in the template.
  - The selected row has buttons to move the layer up or down among its siblings,
    duplicate it, and delete it. **Insert** adds a text, heading, box, or button layer after
    the selected one. Each is an edit to the template, and Undo restores it.
  - Double-click a name to rename the layer. The name is saved on the element as
    `data-layer="Name"`, so it travels with the template; clearing it brings back the name
    from the class.
  - The studio moves markup only where that cannot change what the page does. A layer can
    be dragged only within the block of template logic it started in: the same `{{if}}`
    branch, `{{range}}` body, or `{{define}}`, and only within its own template file. The
    up and down buttons refuse to swap two layers with template logic or text between them.
    Nothing is rearranged in a template whose tags are opened and closed by template logic
    or left unclosed. Those are jobs for the agent or an editor.
- **Styles** (left). The project's tokens as what they are: colors as swatches, fonts as
  specimens, radii as corners. Pick the theme to edit at the top. Clicking a color opens its
  editor; other values edit in place. A change previews in the frames, then writes the file.
  A value a theme does not override shows the base value, and editing it there adds the
  override.
- **Design** (right). The selected layer: which style is being edited and how many layers
  share it, then Layout or Auto layout, Spacing, Size, Typography, Fill, Stroke, Corners,
  and Effects.
  - The **+** beside the style gives the layer a style of its own: it adds a class to the
    layer's tag in the template and an empty rule to the stylesheet, and the panel switches
    to it. Use it before changing one of several layers that share a style. A layer whose
    classes the template builds (`class="{{.kind}}"`) is refused.
  - Button groups set arrangement, direction, distribution, alignment, weight, and stroke
    style. The pressed button is what the style declares; a dashed one is the computed value
    when it declares nothing. Pressing the pressed button removes the declaration.
  - The spacing box shows margin around padding around the layer's size, one field per
    side. A side that lives in a `padding` or `margin` shorthand is rewritten there.
  - A color opens a popover of the project's color styles as swatches, previewed on hover,
    with a field for any other value.
  - Font lists the font styles, radius offers the radius styles as chips, and length fields
    suggest matching tokens and step with the arrow keys.
- **Code** (right). The layer's template file and line with the lines around it, and each
  CSS rule that matches it with its file and line, the winning rule first. Edit a value,
  remove a declaration, or add one.
- **Agent.** A prompt docked under the canvas; the conversation opens above it. The page,
  width, theme, and selected layer go with every message. Images can be attached or pasted.
- **Issues** (left). Check the visible frames for overflow, clipped text, low contrast, small touch targets, and broken or unlabeled images. Select a finding to focus its layer on the canvas. A source stamp gives the template file and line. Use **Recheck** after changing the rendered page.
- **Undo** (or Ctrl+Z) restores the last Studio write. If a file changed again in an editor or agent, Studio pauses and shows the on-disk lines and the proposed restoration. Resolve the conflict in your editor. Direct agent file edits remain in your working tree.

## How files are edited

A style edit replaces one declaration and keeps the surrounding formatting. Studio
checks the contents it originally read before publishing a batch. If a later file
conflicts or a write fails, it attempts to roll back earlier replacements in the batch.
Each rollback also checks for subsequent edits.

Studio stores the displaced file at
`.hyperchi-studio-recovery/<UTC timestamp and ID>/<project-relative path>/before`.
It moves the original into recovery, verifies those exact bytes, then uses a hard link
to install the completed replacement only if the live path is still vacant. A concurrent
save that recreates the path stays there. An editor holding an older file descriptor
continues writing to the retained file, including after Studio exits. Studio does not lock other editors. Undo shows the
recovery path and a diff when it detects one of these late writes.

The publication requires same-volume hard links. A reader can briefly see a missing
path during replacement. If Studio exits during a write, the entry can also contain
`next`, Studio’s staged proposal. If the live path is missing, close other writers and
recover the version you want from that entry. If the path exists, compare or merge
with it first.

Keep the recovery directory private and exclude it from deployment archives and custom
Docker build contexts. It contains its own Git ignore rule. Studio retains recovery
files after restart and after an edit leaves the 200-step Undo history. After closing
Studio and the editors that might still hold those files open, review and remove
unneeded entries to reclaim space.

## The agent

The studio starts the agent as a subprocess in the project directory:

- `claude -p --output-format stream-json`, with the design guide appended to the system
  prompt, the studio's MCP server as its only MCP server, and `Read`, `Edit`, `Write`,
  `Glob`, and `Grep` for templates. It has no shell.
- `codex exec --json` in the workspace-write sandbox, with the studio's MCP server and its
  tools approved. Codex has no system-prompt flag, so the guide leads the first message.

The subprocess receives platform directories, the executable search path, locale and certificate settings, its own login configuration, and a scoped Studio MCP credential. With `--use-api-key`, the selected provider's billing key is passed as well. Project files are still available to the agent's authorized file tools.

### Tools

The agent's tools are few, and each description states its place in the loop.

| Tool | Step | What it does |
| --- | --- | --- |
| `get_context` | 1 | the page, the selection with its rules and its template source (file, line, surrounding lines), stylesheets and their classes, tokens by scope, the project's `DESIGN.md` |
| `get_guidelines` | 2 | guidance by topic: tokens, layout, typography, color, components, motion, structure, anti-patterns, copy |
| `set_tokens` | 3 | change or add tokens, per scope |
| `set_styles` | 3 | change, remove, or add declarations; create a rule |
| `check_layout` | 4 | measure the page in a headless browser: sideways scroll, clipped text, contrast, touch targets, broken images |
| `screenshot` | 5 | render the page or one element |
| `finish` | last | check every stylesheet and template and measure the page at two widths; the work is not done while it returns `complete: false` |

Every write returns `issues`: measured facts such as a color written outside the token list
or a `var()` that names no token.

### The project's design document

A `DESIGN.md` at the project root is the project's own design contract: what each token is
for, the type scale, what to avoid. `get_context` gives it to the agent on every turn. Without
one, the agent is told to treat the tokens and the existing pages as the design.

### Another agent

Any MCP client can use the tools. The server is streamable HTTP at `/__studio/mcp` on the
studio's port and needs the session token as a bearer token. A client that connects is told
to call `get_context` with `guide: true` first, which returns the design guide.

## Security

The editor binds to loopback. Select and Hand inspect a sandboxed copy of the app in which app scripts are disabled. Preview runs app scripts on an isolated loopback origin. Browser storage and sign-in state can differ between the app, interactive preview, and a headless snapshot. Only the local editor can publish a snapshot.

Studio checks the editor host and browser write origin, guards its APIs, and confines its own file operations to the opened project. The LAN listener serves a paired PNG and has no project, proxy, or agent routes. The app's own server and asset server have their own network settings.

`check_layout`, `screenshot`, and the measuring half of `finish` need Chrome or Chromium on
the machine. Without one, those tools say so and the rest works.
