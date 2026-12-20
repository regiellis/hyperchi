# Typography

- Two families at most: one for display or headings if the project has it, one for text.
  Monospace only for code and data. Use the project's font tokens.
- Hierarchy needs few levels: a display size, a section heading, a subheading, body, and
  small print. Make neighbouring levels clearly different (a ratio of about 1.25 or more) or
  the same.
- Body text is 1rem or a little larger, with a line height near 1.5 to 1.7. Headings are
  tighter, 1.05 to 1.25, with slightly negative letter spacing at large sizes.
- Line length for reading text stays between 45 and 75 characters.
- Weight carries emphasis before size does. Use two or three weights.
- Uppercase is for short labels only, with added letter spacing and a small size.
- Numbers that update or sit in columns use `font-variant-numeric: tabular-nums`.
- `text-wrap: balance` on headings and `text-wrap: pretty` on paragraphs where the browser
  supports them.
- Never fake a heading with a styled `<div>`. Pick the element for its meaning and style it
  with a class.
