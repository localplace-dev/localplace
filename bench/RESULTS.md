# Results

## 2026-12-17: four-bug site, Sonnet 5.5, 3 runs each

Task: fix the fixture at phone and desktop size, confirm in a rendered page.
Every run fixed all 4 bugs (grade.sh: 0 problems left).

| | plain (avg) | localplace (avg) | change |
|---|---|---|---|
| Context re-read (cache read) | 255K | 130K | -49% |
| Output tokens | 2,881 | 1,707 | -41% |
| Time (median) | 43s | 20s | -53% |
| Steps (turns) | 8.7 | 11.7 | +34% |
| Cost | $0.111 | $0.129 | +16% (one run had a 41K cache write; without it $0.096) |

Plain runs drove headless Chrome from the shell. localplace runs used `look`
(2-3 calls) plus Read/Edit.

Honest reading: on a task this small, dollars are a wash. Fixed costs
(system prompt, tool definitions, cache writes) dominate a 10-step job, and
cache reads are cheap per token. Context and time halved, which should
compound in long sessions (cost = steps x context), but that is not proven
yet. Next: a longer, multi-branch task, and Opus.

## 2026-12-17: three features on three branches, Opus 5.5, 3 runs each

Task (run-long.sh): dark mode, desktop menu grid, cart badge, each on its own
branch, tested, checked at phone and desktop size, committed. localplace runs
used the Pro build (no lane limit). Every run in both modes got all 3
features right and left main unchanged.

| | plain (avg) | localplace (avg) | change |
|---|---|---|---|
| Cost | $0.700 | $0.725 | +4% |
| Context re-read (cache read) | 866K | 908K | +5% |
| Output tokens | 9,063 | 8,324 | -8% |
| Steps (turns) | 22.7 | 30.3 | +33% |
| Time, round 1 | 174s | 92s | |
| Time, round 3 | 130s | 133s | |

Round 2 took ~43 minutes in both modes (something outside the runs stalled
both), so its time is left out.

Honest reading: on Opus, with a capable model that writes its own scripts,
localplace did not save tokens or money on this task. Results were the same
quality. Token savings are NOT a claim we can make from these numbers.

## 2026-12-19: checkout flow bug report, Sonnet 5.5, 3 runs each

Task (run-flow.sh): a customer can't finish ordering on a phone
(sam+shop@example.com, Express shipping). Reproduce it in a rendered page,
fix it, go through the checkout again to confirm. Two planted bugs: the
email check rejects "+", and Express has no price (total shows $NaN).
Graded by placing the order in privvy at phone size (grade-flow.sh).
localplace runs had Claude Code's normal tools too (Bash, Read, Edit).

Every run in both modes fixed both bugs and passed the grader.

| | plain (avg) | localplace (avg) | change |
|---|---|---|---|
| Cost | $0.161 | $0.133 | -17% |
| Time | 31s | 40s | +29% |
| Steps (turns) | 9.3 | 13.0 | +39% |
| Context re-read (cache read) | 214K | 340K | +59% |

How they checked their work: plain runs wrote headless-Chrome scripts in
the shell and went through the order. localplace runs, given both, used
localplace for the browser part in 3 of 3 runs (look, privvy_open,
privvy_act) and wrote no browser scripts.

Honest reading: same quality, and on a task this small the differences are
within run-to-run noise (plain cost ranged $0.10-0.20). No savings claim.
The one clear signal is preference: with a shell and localplace both
available, the agent chose localplace's tools to drive the page every time.

## verify: one call for test + look + commit (2026-12-19, Opus 5.5)

Same long task (three branches, each tested, checked at phone and desktop
size, committed). localplace runs had the new verify tool, which runs the
tests, takes the screenshots and commits only what passed, in one call.

| run | turns | cost | time | branches passing |
|---|---|---|---|---|
| plain | 24 | $0.85 | 159s | 3/3 |
| localplace + verify #1 | 51 | $1.19 | 195s | 3/3 |
| localplace + verify #2 | 28 | $0.67 | 125s | 3/3 |

Earlier plain runs: 21-25 turns, $0.68-0.72.

Honest reading: verify did not cut turns. The agents called it (3 times
each) but also kept calling look (5 times each), and spent turns on
loading tools (ToolSearch x2) and on brief and rules at the start. Run #1
also installed a headless browser and wrote its own scripts anyway. Plain
runs were already efficient: they wrote one shell script that did all
three branches. On a task this small there is little ceremony to remove;
a big gain has to come from somewhere else: real projects, where setup and checking cost far more.

## Real app: Shopline (2026-12-19, Opus 5.5)

run-app.sh: an Express + SQLite + Vite shop that needs npm install, a .env,
database setup and a dev server. Three features on three branches (search,
past orders page, stock with a migration), each tested, checked in a
rendered page and committed. Graded in clean checkouts by grade-app.py.

| run | turns | cost | time | branches passing |
|---|---|---|---|---|
| plain | 45 | $1.11 | 263s | 3/3 |
| localplace | 42 | $1.27 | 301s | 3/3 |

One run each (two more were cut off by a usage limit and don't count).
Same result both ways. Target for the next phase: a third of plain's
turns, cost and time on this task.

## Three agents at once: Shopline (2026-12-20, Opus 5.5, 1 run each)

`run-parallel.sh`: three agents started at the same moment on one computer, one
per branch (search, orders, stock). Plain: each in its own git worktree (the
usual way today). localplace: each in the project folder with localplace's
tools, told to use a lane. Same features and grader as the Shopline run.

| | features | wall time | turns (3 agents) | cost | project folder |
|---|---|---|---|---|---|
| plain + worktrees | 3/3 | 172s | 52 | $2.01 | untouched |
| localplace | 3/3 | 124s | 75 | $2.13 | untouched |

- Nothing broke for plain. Worktrees plus `PORT` were enough; each worktree's
  `.env` points at its own database file, so the databases never met.
- Both hit the same real clash: Vite's live-reload uses a fixed port (24678),
  so the second copy of the app crashes or logs a websocket error. Plain saw
  EADDRINUSE; localplace agents saw it through `look`'s console errors. Lanes
  give each version its own app port but not its other ports.
- Both fixed it the same way, in `server.js`, outside their feature: 2 of 3
  branches in each run carry that same unrelated change.
- localplace finished 48s sooner (the slowest agent) but took 23 more turns and
  $0.12 more (tool loading, brief, rules, lane_ready).
- One run each: too few to call the time difference real.

Verdict: on this app, running agents in parallel is not where plain breaks.
The one real failure (a fixed second port) wasn't handled by localplace
either.

## Project map: one Shopline feature (2026-12-21, Opus 5.5, 2 runs each)

`run-draw.sh`: one agent builds the orders feature (route, page, test,
commit). Plain Claude Code both ways; "set" adds the project map
(`localplace map`, read from the code without AI, ~250 tokens) to the
prompt.

| | passed | turns | input tokens | cost | time |
|---|---|---|---|---|---|
| plain | 2/2 | 23, 16 | 728K, 636K | $0.82, $0.50 | 140s, 114s |
| with the map | 2/2 | 12, 13 | 424K, 452K | $0.56, $0.40 | 83s, 87s |

- Averages: turns 19.5 → 12.5 (−36%), input tokens 682K → 438K (−36%),
  cost $0.66 → $0.48 (−27%), time 127s → 85s (−33%). Both passed every check.
- The agents with the map skipped most of the looking around: no `for`/`ls`
  sweeps of the repo, fewer `cat`s.
- Two runs each on a tiny app, and plain alone varied 16–23 turns. A first
  sign, not a result: next is more runs and a bigger project.

## Project map on a bigger project: RealWorld API (2026-12-21, Opus 5.5, 5 runs each)

`run-rw.sh` / `grade-rw.py`: gothinkster/node-express-realworld-example-app
(Express, Prisma, Postgres, ~40 source files). Task: `readingTime` on every
article the API returns, wherever it returns one (endpoints not listed:
favorite/unfavorite build their reply outside the shared mapper). Graded on
the running API (create, list, single, feed, update, favorite, unfavorite)
plus the project's tests and a new test.

| | passed | turns (avg) | input tokens (avg) | cost (avg) | time (avg) |
|---|---|---|---|---|---|
| plain | 5/5 | 15.0 (11–22) | 592K | $0.48 | 107s |
| map in the prompt (~1.8K tokens) | 5/5 | 15.8 (11–21) | 558K | $0.47 | 119s |
| localplace with `project_map` | 5/5 | 17.4 (13–25) | 657K | $0.51 | 128s |

- No gain. The map in the prompt was within noise of plain (−6% input
  tokens, +0.8 turns); Shopline's −36% did not hold on a bigger project.
- With localplace connected, agents never called `project_map` (0 of 5),
  despite the instructions; they paid for localplace's tool list instead.
- Opus finds code on a 40-file repo in a few greps; the map tells it where
  things are but it still reads those files to change them.
- The map work found and fixed real gaps (router prefixes, call paths,
  service-level tests), committed 9541211.
