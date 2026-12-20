# Display (draft)

How tess shows issues to a person: the forms an issue takes, the roles text carries, the one theme that colours them, and the rules that keep styled and plain output the same text. Decided 2026-12-10 under tess-xza, from five research notes in [docs/research/](../research/) (output conventions, peer trackers, information design, terminal colour practicalities, CLI/TUI shared language), each ending with where the earlier plan went wrong. Vocabulary: [GLOSSARY.md](../../GLOSSARY.md), "Presentation". Command surface: [cli.md](cli.md). The TUI (tess-ydo) renders through the same package and roles; its own decisions get their own ADR.

## Principles

1. **Colour never carries meaning alone.** Every role has a carrier that survives without colour: a symbol, a word, or a position. Colour restates it. Status is its symbol; priority is its `P<n>` token; workability is the symbol again. This is Primer's rule ("only use color to enhance meaning, not to communicate meaning") and WCAG 1.4.1, and it is what makes the next rule possible.
2. **One text.** Plain output is styled output minus the escape codes: same characters, same columns, same order. Nothing is added for pipes and nothing is taken away. `--json` is the machine form; plain is for people whose terminal, environment or paste target has no colour, and for the agent reading a pipe.
3. **Luminance encodes one thing: workability.** A workable issue's title is full strength; a title that is not workable is dim. Nothing else uses dimness to mean something, and the symbol and the ID are never dimmed, so the status is the last thing a dim row loses. Two tiers only; the literature puts three to four as the ceiling for small marks and we leave margin.
4. **Hue is for categories, and there are few.** Status hues, red for the one alarm (P0, and `fail`), and the doctor levels. Headings are bold, not coloured; labels, types and metadata are dim. The hue budget is spent where scanning matters.
5. **The terminal's palette is the palette.** Roles map to the sixteen ANSI colours, the default foreground and faint. A user's gruvbox, Catppuccin, Solarized or Darcula decides what green is; tess never asks what the background is and never paints over the theme. Fixed truecolor values downsample badly on 256-colour terminals (our greys came out cyan and blue) and background detection stalls up to four seconds on a pty with nothing behind it; both problems vanish when there are no fixed colours.
6. **The same rendering code serves the CLI and the TUI.** One package turns an issue into cells for a form; the TUI composes those cells, it does not restyle them. Tools that shared configuration but not code (Taskwarrior and its TUIs) spent years on "the TUI doesn't match" issues.

## Roles

Content roles, used by the CLI now:

| Role | Carrier without colour | Built-in look |
|---|---|---|
| `text` | the text | default foreground |
| `dim` | the text | faint |
| `status.ready` `status.waiting` `status.in-progress` `status.pending-review` `status.held` `status.done` `status.omit` | the status symbol, or the status word in long form | green, yellow, cyan, magenta, blue, default foreground, default foreground |
| `priority.0` | the `P0` token | red |
| `title.workable` | the symbol beside it | default foreground |
| `title.unworkable` | the symbol beside it | faint |
| `type` | the word | faint |
| `label` | the words | faint |
| `heading` | position (a line of its own) | bold |
| `field` | position (the key column) | faint |
| `body` | position | default foreground |
| `meta` | position | faint |
| `context` | position (an ancestor header in a tree) | faint |
| `ok` `info` `warn` `fail` | the level word in doctor output | green, blue, yellow, red |
| `fix` | the `fix:` and `hint:` prefixes | faint |
| `diff.removed` `diff.added` | the `[-…-]` and `{+…+}` markers of a word diff in `show --history` | red, green |

Priorities other than P0 have no role: the token is `text`. `status.done` and `status.omit` were faint in the first draft; loop 3 found that at odds with principle 3 and the table now follows the principle (tess-d5i, 2026-12-13). A `prefix` role that dimmed the ID's prefix inside a long form went the same way: the ID is whole and full strength wherever it appears. The diff roles were added the same day: a word diff had borrowed `fail` and `ok`, and a role names a meaning, so a theme can give a diff its own colours. Chrome roles, reserved now so a theme stays valid when the TUI arrives, unused by the CLI: `selection`, `selection.unfocused`, `frame.focused`, `frame.unfocused`, `match`, `hint`.

## Theme

tess ships one theme. It is a value with two parts: `colors`, a role to a colour, and `symbols`, a status to a glyph in each symbol set. A colour is an ANSI name (`green`), `default` (the terminal's foreground), or `faint`; each entry also has a slot for an exact hex colour, empty in the built-in theme, for the user-defined themes that come later (follow-up issue under tess-xza). No italic anywhere; bold on headings only. The theme is not a file in v1; its shape is what a theme file will load into.

The symbol sets, picked by `display.symbols`:

| Status | `unicode` (default) | `ascii` | `nerd-font` |
|---|---|---|---|
| ready | ○ U+25CB | `o` | chosen when built |
| waiting | ◷ U+25F7 | `w` | |
| in-progress | ◐ U+25D0 | `>` | |
| pending-review | ≈ U+2248 | `~` | |
| held | ⊝ U+229D | `=` | |
| done | ✓ U+2713 | `x` | |
| omit | × U+00D7 | `-` | |

Why these: none has the Unicode Emoji property, so no terminal substitutes a colour emoji or a double cell. ❄ U+2744 (held until now) is emoji-capable and present in only three of twelve common terminal fonts; ✗ U+2717 is missing from Fira Code, Cascadia, Hack and Monaco; ⊖ sat beside beads's and linear-cli's ⊘ with a different meaning, and looked too much like the held glyph. ◷ reads as a clock face and belongs to the same circle family as ○ ◐, so a font that lacks one lacks all three and falls back consistently. ○ ◐ ≈ × are East Asian Ambiguous width, which is harmless at the head of a line. A Nerd Font cannot be detected from a process, so the set is a setting, as lazygit, eza and gh-dash do it. The ASCII letters are a first draft: `=` and `-` are close, follow-up issue under tess-xza.

## Forms

**Short**: the symbol and the ID. `○ tess-mr0`. Used wherever an issue is referred to inside another issue's display (parent, blockers, children). The ID is never dimmed, prefix included (principle 3).

**Medium**: one line, columns in this order: symbol, ID, `P<n>`, type, title, labels. Fixed, narrow columns first; the one flexible column; decoration last. Labels after the title is what every peer but beads does. Type is a word (`task`, `bug`, `feat`, `epic`, `chore`), dim, never hidden, so plain output stays unambiguous. Column widths come from every row in the list, so nothing shifts between rows. Rows are grouped under ancestor headers (`context`) when the list is a tree ([cli.md](cli.md), "Output").

```
○ tess-c9b  P3  feat   Homebrew formula                                      dist
◐ tess-ydo  P2  feat   A Bubble Tea TUI issue reader                        ui, tui
⊝ tess-i9s  P3  feat   Real man pages                                       docs
```

**Long**: a headline, the title, the fields that have a value, then the sections. The headline is the medium row's fixed columns, `<symbol> <id>  P<n>  <type>`, with `held: <reason>` or `omit: <reason>` appended when the issue is held or omitted with a reason (ADR-0018 requires one, so a person must be able to read it). The title is on its own line in its workability colour. Then, as `field` keys with aligned values, every stored field that has a value and nothing else: parent, owner, assignee, labels, due, blocked by, blocks, children, related, discovered from, discovered, created, updated, retired; lists of issues are in short form, wrapped by whole item so a symbol never parts from its ID. The word `blocked` and the status a hold replaced are not fields: the waiting symbol carries the first and the history the second (tess-eu0, 2026-12-13). Then the texts that are set (`Description`, `Design`, `Acceptance`, `Notes`), `Comments` as `show` prints them today, and `Tree` (the children in medium form) when there are children; with `--tree` the children are nested with theirs. Blockers are the `blocked by` field and never rows of the Tree: repeating each blocker's chain under every dependant ran an epic's tree to ninety lines (tess-9ko, 2026-12-13). Each section is a `heading` line with no colon, its content indented two spaces. Every peer converged on headline-then-non-empty-fields; a fourteen-row table with `none` in half the rows was the earlier plan.

```
⊝ tess-i9s  P3  feat  held: waiting on the ADR-0020 decision
Real man pages

parent      ⊝ tess-2pu
labels      docs
created     2026-12-09T06:53:35Z by claude:ea365d5c
```

## Width

On a TTY the width is the terminal's, 80 when it cannot be read. The title takes what the fixed columns leave, with a floor of 20 cells, and is cut with `…`; when the floor cannot be met the labels column is dropped, and the floor holds even then, so on a very narrow terminal a row may run past the edge rather than lose its title. When a labels column follows, the title column is padded to the widest title in the list, not to the terminal's edge. Off a TTY nothing is truncated and no width applies: an agent reading `tess ready` through a pipe sees whole titles (gh's rule).

## Colour on and off

`--color=auto|never|always` is a global flag; the convention is ripgrep's, eza's and fd's. `auto`, the default, styles when stdout is a terminal and `NO_COLOR` is unset or empty; a non-empty `CLICOLOR_FORCE` makes it `always`. `never` strips every attribute, bold and faint included, so plain means plain. `--json` is never styled. Precedence: the flag, then the environment, then the user config file, then the default. stderr is styled by the same rules with its own terminal test: an error in a terminal has `error:` in the `fail` role and `hint:` in the `fix` role, while an error into a pipe or a log is plain whatever stdout is, and `--json` leaves both streams unstyled (2026-12-13; stdout was the only test in the first build, which said nothing about where stderr went).

## User config

Display preferences are a person's, not a repository's, so they live outside the database (whose `config` table travels with sync) in `$XDG_CONFIG_HOME/tess/config.json`, else `~/.config/tess/config.json` on Unix and macOS and `%AppData%\tess\config.json` on Windows (gh's rule). JSON because the standard library reads it, because `.claude/settings.json` means the same person already edits JSON for this repository, and because a theme file's shape is nested. Keys: `display.color` (`auto`, `never`, `always`) and `display.symbols` (`unicode`, `ascii`, `nerd-font`). `tess doctor` reports its path, whether it was read, and the first line it could not parse. No run of tess creates the file as a side effect (git, ripgrep and fd write no config until asked; the loop sandbox and CI may not be able to write to the home directory at all): `tess config` creates it on its first write, and doctor's `info` line for a missing file gains a `fix:` naming that command (2026-12-15, tess-s6t). One bad key, or a value that is null or not a string, makes the whole file count as absent: the defaults apply and only doctor says why. Doctor's checks after `repository` do not run outside a git repository, the config check among them; running doctor from outside a repository to check the file is not supported. `tess config` (decided 2026-12-19, tess-s6t) is how the file is read and written without an editor: `list`, `get KEY`, `set KEY VALUE` and `unset KEY`, the verbs git config has had since 2.46, with `edit` left out because the file has two keys and no sections. It runs outside a repository, since the file is the person's. `get` and `list` answer "what will tess do" rather than "what does the file say": a key the file does not set shows its default, marked `(default)` in plain output and `source: default` in JSON, so an agent reading a key before it formats something always gets a value; every known key is in the listing, so the listing is also the list of keys. They read the file alone, not `NO_COLOR` or `--color`, which `doctor` and the help explain. `set` and `unset` rewrite the file around the one key and keep keys tess does not know, so a newer tess's file survives an older tess; a file that is not a JSON object is refused, not overwritten (`config_invalid`), while a bad value under a known key is replaced by `set` and reported by `get`. Allowed values are in `tess config --help`, a table generated from the same registry the parsers read, and in the message of a bad value; the listing does not carry them, because `display.theme` (tess-sy6) has no closed set and the column would read differently per row. Not in the orientation, like setup and version: it is a setup-time command.

```json
{ "display": { "color": "auto", "symbols": "nerd-font" } }
```

## Dependencies

Rendering goes through Lip Gloss v2 (styles shared with the TUI), `x/ansi` (strip, width, wrap, truncate) and `x/term` (the terminal's size), recorded as an amendment to [ADR-0020](../adr/0020-v1-dependencies.md). `colorprofile` arrives with Lip Gloss and is not called: it reads `NO_COLOR` and `CLICOLOR_FORCE` as booleans and keeps bold and faint under `NO_COLOR`, which is not this contract, so the environment is read by hand (loop 3, tess-cr6). Lip Gloss's background query and adaptive colours are not used (principle 5).

## Deferred

User-defined theme files; the Nerd Font glyphs; tuning the ASCII set; the TUI and its chrome roles' looks (own ADR, under tess-ydo).
