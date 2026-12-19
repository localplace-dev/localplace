# localplace benchmark

Does localplace make an AI coding agent cheaper? Same task, same model, two
ways, measured from Claude Code's own usage numbers.

- `fixture/`: a small site with four planted bugs (layout that sticks out on
  phones, a console error, a missing image, tap targets that are too small).
- `run.sh plain|localplace [model]`: copies the fixture, serves it, gives
  Claude Code the task. `plain` has Claude Code's normal tools; `localplace`
  adds `localplace mcp`. Writes `results/<mode>-<time>.json` with steps,
  tokens, cost, time, and what was left unfixed.
- `fixture-flow/`, `run-flow.sh`, `grade-flow.sh`: a checkout with two bugs
  that only show by going through it (a customer's bug report); graded by
  placing the order in privvy at phone size.
- `grade.sh URL`: checks the page at phone and desktop size with privvy and
  counts the problems left. 0 = fixed.

Needs a signed-in `claude` (or `CLAUDE=/path/to/claude`), `localplace`
(`LOCALPLACE_BIN`), and privvy 0.1.5+ (`LOCALPLACE_PRIVVY`).

    ./run.sh plain
    ./run.sh localplace
