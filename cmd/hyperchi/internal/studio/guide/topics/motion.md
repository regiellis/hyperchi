# Motion

- Motion explains a change of state. If it explains nothing, leave it out.
- Durations: 120 to 200ms for hover and small state changes, 200 to 350ms for something
  entering or leaving. Use the project's duration and easing tokens when it has them.
- Animate `opacity` and `transform`. Name the properties in `transition`; never
  `transition: all`.
- Things enter once and then hold still. No looping animation except a deliberate live
  indicator.
- Page changes may use the View Transitions the layout already enables. Keep them short.
- Every animation has a static parallel under `@media (prefers-reduced-motion: reduce)`.
- Avoid: fade-up on every section, hover scale on cards, parallax, bouncing.
