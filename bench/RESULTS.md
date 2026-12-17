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
