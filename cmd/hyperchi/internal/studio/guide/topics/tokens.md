# Tokens

Tokens are custom properties on `:root`. They are the only place a raw color, font stack, or
radius is written.

## Reading them

`get_context` groups tokens by scope. The base scope (`:root`) holds every token. Theme
scopes (`:root.dark`, `:root[data-theme="light"]`, `@media (prefers-color-scheme: dark)
:root`) override some of them. A token's type is read from its value: color, length, font,
time, easing, number, shadow, or alias (a `var()` pointing at another token).

## Roles to look for

Most projects carry these roles under their own names. Match by role, never by guessing.

| Role | Common names | Job |
| --- | --- | --- |
| Ground | `--ground`, `--paper`, `--canvas` | the page background |
| Surface | `--surface`, `--panel`, `--raised` | cards and lifted areas |
| Ink | `--ink`, `--text` | headings and primary text |
| Secondary ink | `--ink-2`, `--body`, `--muted` | body and supporting text |
| Rule | `--rule`, `--hairline`, `--border` | lines between things |
| Accent | `--accent`, `--primary` | the one action color |
| Status | `--ok`, `--warn`, `--error` | state only, never decoration |

## Changing them

- Restyling the whole product: change token values. Do it as one `set_tokens` call so the
  themes move together.
- A dark value is not the light value inverted. Keep contrast: body text at 4.5:1 against
  its background, large text and controls at 3:1.
- Keep ramps in order. If `--ink-2` is lighter than `--ink` in the light theme, it stays
  between ink and ground after your change.
- Spacing in many projects is literal values, not tokens. Follow the scale already in the
  file (often 0.25rem steps). Promote a spacing value to a token only when the user asks for
  a spacing system.

## Adding one

1. Check that no existing token already means it.
2. Name it for its role.
3. Add it to the base scope and, for a color, to every theme scope.
4. Use it in at least one rule in the same step. An unused token is clutter.
