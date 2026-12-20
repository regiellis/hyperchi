# Components

Before you write a component, look for it. `get_context` lists the classes the stylesheet
already defines. A project usually has its buttons, inputs, cards, and navigation; reuse
them, and extend with a modifier class (`btn btn-small`) instead of a parallel component.

## Building one

- Name the block for what it is (`plan-card`), and its parts with the block as a prefix
  (`plan-card-price`). Follow the naming the file already uses.
- Give every interactive element its states: hover, `:focus-visible` with a visible ring,
  disabled, and the current or selected state where one exists.
- Buttons: one primary per view. Secondary actions are quieter (outline or plain). Label
  them with the outcome ("Save changes"), never "Submit" or "Click here".
- Forms: a visible `<label>` for every field, errors beside the field they belong to, and
  the error state in color plus text.
- Cards hold one subject. If every card in a row has the same icon-heading-sentence shape,
  ask whether the content really is that uniform; vary the layout when it is not.
- Tables keep numbers right-aligned and tabular, headers quiet, and row rules light.
- Empty, loading, and error states are part of the component. A list needs a line for when
  it has nothing in it.

## In this framework

- A fragment swapped in by htmx must stand on its own: its classes come from the shared
  stylesheet, and it carries no script.
- Local interactivity uses `hc-data`, `hc-on:click`, `hc-show`, and `hc-text`. State lives
  in a component registered in the project's script file, never inline.
