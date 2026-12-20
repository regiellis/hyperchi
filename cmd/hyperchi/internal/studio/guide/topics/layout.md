# Layout

- Start from content: what is the one thing this view is for, and what does the eye need
  first, second, third.
- A page has a small number of widths: the frame (the widest content gets), a narrower
  reading measure (45 to 75 characters per line), and the gutter. Reuse the project's width
  tokens; do not introduce a fourth width for one section.
- Grid for two dimensions, flex for one. Space siblings with `gap` on the parent, not with
  margins on the children.
- Vertical rhythm comes from a few step sizes used consistently: tight inside a group,
  medium between groups, large between sections. Three sizes, not nine.
- Alignment carries structure. Things that belong together share an edge. Left-align text
  blocks; center only short, self-contained items.
- Mobile first: the base rule is the narrow layout, and a `min-width` media query adds
  columns. Use the breakpoints already in the stylesheet.
- Nothing overflows at 375px wide. Long words, tables, and code blocks get `min-width: 0`,
  wrapping, or their own scroll container.
- Touch targets are at least 44px tall on narrow screens.
- Do not box everything. A section is usually separated by space or one rule, not by a card
  with a border and a shadow. One raised element per section at most.
- `check_layout` reports overflow, clipped text, and small targets as measured facts. Fix
  them before moving on.
