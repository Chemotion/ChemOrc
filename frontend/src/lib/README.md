Rule: one folder per kind of file, and a unit test sits next to the file it tests (a test spanning several goes with its main subject).

- `views/`: one page per rail tab, with the tests of the pages.
- `components/`: reusable pieces, panels, and the screens shown instead of a page (`LoginGate`, `NoInstance`).
- `components/modals/`: every dialog, but `AskDialog`, the card for all questions.
- `state/`: state modules (`*.svelte.js` runes state, plus the app-wide stores in `app-state.js`, the API client `api.js` and the `create...Controller` modules that act on the API and keep their state elsewhere).
- `util/`: plain JS helpers, with no state of their own.
- This folder itself: the shared stylesheet and the cross-cutting source checks.

Every request to the server goes through `state/api.js`, with a path that starts with `/api/` (an instance's from `instancePath`); no other file calls `fetch` (`api-client.test.js` checks it).
