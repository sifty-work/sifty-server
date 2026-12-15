# Architecture requirements

The rules a plan, a build and a review are held to, each with a stable id that requirements and plans cite. `ARCHITECTURE.md` describes how Sifty is built; this file says what must stay true. A rule a script already enforces is named here once and not restated. Each rule says how it is checked: **script** (the named check fails), **test** (the change's plan names it) or **review** (no script can decide it).

A count check is a ratchet: it fails when its count rises above the number recorded beside it, and a change that lowers the count lowers that number in the same commit. The count reaches zero through changes, not by raising the number.

The owner decides changes to this file. A new rule comes from a defect class found more than once, and says which note or check it replaces.

## Server

- **A-LAYERS** Packages, modules, mechanisms, workers and their imports and SQL placement are as `layers.txt` says. Check: script, `scripts/layers.sh` in `make check`. A deviation is a line with its `until:` change, decided by the owner. A package that imports no other package of the repository and runs no SQL is a mechanism, so any module may use it.
- **A-TABLES** Every table has one owner, a module or a mechanism. Only the owner's packages run SQL that names the table. Any other package reads or writes it through the owner's exported functions, or through an interface the reader defines and `cmd/sifty` fills. This includes the queue's `job` table. Check: script, `scripts/layers.sh`, against a `table <name>: <owner>` line per table in `layers.txt`.
- **A-WIRING** `cmd/sifty` builds the parts, connects them and registers routes. A route's handler is a function of the package that owns the route, and `cmd/sifty` passes it its dependencies. An adapter that lets one module use another implements an interface the using module defines and only moves values. A decision the adapter needs, such as a mapping, a match or a rule over the data, is an exported function of the package that owns that data. Check: script, `scripts/layers.sh`, counts the routes registered in `cmd/sifty` with a handler written there. For adapters: review.
- **A-ERRORS** A failure reaches the user as a failure, or the log as an error. It never comes back as an empty value: not `T{}, nil`, not an empty list after an error, and not a web `.catch` that only stops a spinner. Check: review.
- **A-NULL** An array in an API response is `[]`, never `null`. Check: test, which encodes each response type of `api/openapi.yaml` built from no rows and finds no `null` array.

## One way for each job

- **A-ONE** A job that already has a home is extended there, never done a second time beside it. The homes:

| Job | Home |
|---|---|
| Words of a text for matching | `fit` tokens |
| "N years" in a text | `skills.YearsIn` |
| A question or answer as a key | `text.Key` |
| A company's own words | `text.CompanyWords` |
| Place codes in a phrase | `places.Codes` |
| A salary in a text | `analysis.ParseMoney` |
| A list to pick from, with keyboard cursor and outside-click close | behaviour in `web/src/views/OptionList.tsx`, look from the design system's Menu |
| A bottom sheet on the phone | `web/src/views/Sheet.tsx` |
| A message or refusal shown to the user | `Refusal` and `announce` |
| The list of settings sections | one list in `web/src/state` |
| The HTTP contract | `server/api/openapi.yaml`, generated from the Go types; `web/api/openapi.yaml` is only its copy, made by `npm run sync-api`, and equals the copy of the server's main branch, or of the server branch that changes the description and pins this client |

Check: script, `web/scripts/architecture.mjs`, counts the view files that set `role="listbox"` or add a document `mousedown` listener outside `OptionList.tsx`. For the server homes: review. The contract copy: review; on the server the required check `api-pin` refuses a pinned client built against another description.

## Web

- **A-VIEWS** A view imports no request function from `api/client.ts`. Requests go through `state/`. Views compute no verdict or threshold, as `ARCHITECTURE.md` says. Check: script, `web/scripts/architecture.mjs`, counts the view files and the request functions they import. Type-only imports are allowed.
- **A-TOKENS** A style value in `web/src` comes from `web/design/tokens.css` as `var(--…)`, in CSS and in TSX alike. This covers colour, font size and weight, spacing, radius and shadow. The runtime loads `tokens.css` itself and keeps no copy of its values. An exception is listed in `web/design/README.md`. Check: script, `web/scripts/architecture.mjs`, counts the literal colours, the px values in type, spacing, radius and shadow, the numeric font weights, the inline style objects, and the token definitions outside `tokens.css`.
- **A-PHONE** Phone layout rules sit under `.phone`, which `state/phone.ts` sets. No stylesheet uses a `max-width: 767px` query. Check: script, `web/scripts/architecture.mjs`.
- **A-DEAD** Nothing unused stays. Go: `deadcode` in `make check`. CSS: `web/scripts/architecture.mjs` lists the classes that `src/` defines and never names, except prefixes built at run time (`tier`, `stage-`, `sb-tier`).
