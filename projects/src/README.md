Sources of the Chronomap specification set. Edit these files, never the generated
`projects/specifications.*` and `projects/spec/*`.

Build:  python3 projects/build.py     (needs only Python 3; fails on a broken link)

Format (a small markdown subset):

- Header: `key: value` lines (title, group, order, summary, status), then a line with `---`.
- `##` / `###` / `####` are numbered sections 1 / 1.1 / 1.1.1; `{#anchor}` at the end of a heading names it.
- `**bold**`, `code`, `[text](doc-id#anchor)` for links between documents (checked on every build).
- `- ` and `1. ` lists (nest with two spaces), `|` tables, `> ` notes, fenced code blocks.
- A code fence `include <path> [first last]` pulls a file from `projects/src/include/` or from the repository.
