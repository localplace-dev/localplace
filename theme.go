package main

// Space glass: the look localplace.dev and the command center share, for the
// pages localplace serves into privvy (the lane panel, All lanes, merge) and
// the tester page. A night sky behind frosted-glass cards and pill buttons.
// Appended after each page's own CSS, so it only overrides the look.

const spaceSky = `html{min-height:100%;background:radial-gradient(1.2px 1.2px at 14% 22%,rgba(230,236,255,.85),transparent 60%),radial-gradient(1px 1px at 72% 12%,rgba(230,236,255,.7),transparent 60%),radial-gradient(1px 1px at 38% 78%,rgba(230,236,255,.6),transparent 60%),radial-gradient(1.3px 1.3px at 86% 64%,rgba(230,236,255,.75),transparent 60%),radial-gradient(700px 420px at 6% -8%,rgba(124,92,230,.38),transparent 62%),radial-gradient(800px 480px at 98% -12%,rgba(56,112,236,.40),transparent 60%),radial-gradient(1100px 360px at 50% 118%,rgba(255,156,100,.20),transparent 64%),linear-gradient(180deg,#070a1c 0%,#05060d 50%,#080b18 100%);background-attachment:fixed}
body{background:transparent}`

const glassCard = `background:radial-gradient(120% 80% at 0% 0%,rgba(255,255,255,.07),transparent 55%),linear-gradient(180deg,rgba(255,255,255,.07),rgba(255,255,255,.025));border:1px solid rgba(255,255,255,.11);box-shadow:inset 0 1px 0 rgba(255,255,255,.08),0 20px 50px -26px rgba(0,0,0,.8);-webkit-backdrop-filter:blur(18px) saturate(140%);backdrop-filter:blur(18px) saturate(140%)`

// panelSpaceCSS goes after panelCSS (and compareCSS).
const panelSpaceCSS = `
:root{color-scheme:dark;--fg:#eef1f8;--muted:rgba(214,222,240,.64);--bg:transparent;--card:rgba(255,255,255,.05);--line:rgba(255,255,255,.11);--ok:#5fd38a;--bad:#ff7b72;--acc:#8fb3ff;--you:#d4b3ff}
` + spaceSky + `
header{background:rgba(6,8,18,.55);border-bottom:1px solid rgba(255,255,255,.07);-webkit-backdrop-filter:blur(18px);backdrop-filter:blur(18px)}
section,details{margin:10px;border-radius:18px;border-bottom:0;` + glassCard + `}
h2{color:#cfe0ff;font:700 10.5px/1 ui-monospace,Menlo,Consolas,monospace;letter-spacing:.12em}
textarea{border-radius:14px;background:rgba(0,0,0,.25)}
button{border-radius:999px;height:32px;padding:0 14px;background:rgba(255,255,255,.06);border-color:rgba(255,255,255,.11)}
button:hover{background:rgba(255,255,255,.1)}
#send,.go{background:#f4f6fc;border-color:#f4f6fc;color:#070a16}
.confirm{background:#5fd38a;border-color:#5fd38a;color:#06130b}
.pill{background:rgba(255,255,255,.05)}
li img,td img{border-radius:12px}
#inv img,#tqr{border-radius:14px}
.card{border-radius:18px;` + glassCard + `}
table{border-collapse:separate;border-spacing:0;border-radius:18px;overflow:hidden;` + glassCard + `}
th,td{border:0;border-bottom:1px solid rgba(255,255,255,.07);border-right:1px solid rgba(255,255,255,.07)}
th{background:rgba(10,13,28,.75);-webkit-backdrop-filter:blur(18px);backdrop-filter:blur(18px)}
td.sec{background:rgba(143,179,255,.07);color:#cfe0ff}
`

// cotestSpaceCSS goes after cotestCSS (the page testers open on their phones).
const cotestSpaceCSS = `
:root{color-scheme:dark;--bg:rgba(0,0,0,.25);--card:rgba(255,255,255,.05);--fg:#eef1f8;--muted:rgba(214,222,240,.64);--line:rgba(255,255,255,.11);--acc:#8fb3ff;--ok:#5fd38a;--bad:#ff7b72;--host:#d4b3ff}
` + spaceSky + `
header,section{border-radius:22px;` + glassCard + `}
.eyebrow{display:inline-block;color:var(--fg);font:700 11px/1 ui-monospace,Menlo,monospace;letter-spacing:.12em;text-transform:uppercase;padding:7px 11px;border-radius:999px;background:rgba(255,255,255,.07);border:1px solid var(--line)}
h1{font:800 26px/1.15 -apple-system,system-ui,sans-serif;letter-spacing:-.02em;margin-top:10px}
input,textarea{border-radius:14px}
button,.btn{border-radius:999px;background:rgba(255,255,255,.06)}
.primary{background:#f4f6fc;border-color:#f4f6fc;color:#070a16}
.note{border-radius:14px}
li img{border-radius:12px}
`

// classicPalettes are the two classic looks' colors (the same as
// localplace.dev's and the command center's): light gray, and dark mode.
const classicPalettes = `
html[data-theme="classic"]{color-scheme:light;--k-bg:#f0f0f0;--k-panel:#ffffff;--k-fg:#000000;--k-muted:#3c3c3c;--k-border:#adadad;--k-hair:#dfdfdf;--k-link:#0066cc;--k-btn:#e1e1e1;--k-hover:#e5f1fb;--k-focus:#0078d7}
html[data-theme="classic-dark"]{color-scheme:dark;--k-bg:#202020;--k-panel:#2b2b2b;--k-fg:#ffffff;--k-muted:#c5c5c5;--k-border:#555555;--k-hair:#3a3a3a;--k-link:#60cdff;--k-btn:#373737;--k-hover:#424242;--k-focus:#60cdff}
`

// panelClassicCSS goes after panelSpaceCSS: the classic looks for the lane
// panel (privvy's sidebar), All lanes and the merge page, when the person
// picked one (the page's <html data-theme>, see themedHTML).
const panelClassicCSS = classicPalettes + `
html[data-theme^=classic]{--fg:var(--k-fg);--muted:var(--k-muted);--bg:var(--k-bg);--card:var(--k-panel);--line:var(--k-border);--acc:var(--k-link);--you:var(--k-link);--ok:#3aa53a;--bad:#d13438;background:var(--k-bg)}
html[data-theme^=classic] body{background:var(--k-bg);color:var(--k-fg);font-family:"Segoe UI",Tahoma,system-ui,sans-serif}
html[data-theme^=classic] a{color:var(--k-link)}
html[data-theme^=classic] header{background:var(--k-panel);border-bottom:1px solid var(--k-hair);-webkit-backdrop-filter:none;backdrop-filter:none}
html[data-theme^=classic] :is(section,details,.card,table){background:var(--k-panel);border:1px solid var(--k-border);border-radius:0;box-shadow:none;-webkit-backdrop-filter:none;backdrop-filter:none}
html[data-theme^=classic] h2{color:var(--k-fg)}
html[data-theme^=classic] pre{color:var(--k-fg)}
html[data-theme^=classic] textarea,html[data-theme^=classic] input{border-radius:0;background:var(--k-panel);border:1px solid var(--k-border);color:var(--k-fg)}
html[data-theme^=classic] button{border-radius:0;height:28px;background:var(--k-btn);border:1px solid var(--k-border);color:var(--k-fg)}
html[data-theme^=classic] button:hover{background:var(--k-hover);border-color:var(--k-focus)}
html[data-theme^=classic] :is(#send,.go){background:var(--k-btn);border:2px solid var(--k-focus);color:var(--k-fg)}
html[data-theme^=classic] .confirm{background:var(--k-btn);border:2px solid #3aa53a;color:var(--k-fg)}
html[data-theme^=classic] .pill{background:var(--k-btn);border:1px solid var(--k-border);border-radius:0}
html[data-theme^=classic] .views button{border-radius:0;border:1px solid transparent;background:transparent;color:var(--k-muted)}
html[data-theme^=classic] .views button.on{background:var(--k-panel);border-color:var(--k-border);color:var(--k-fg)}
html[data-theme^=classic] .talklog li{background:var(--k-bg);border-radius:0;border:1px solid var(--k-hair)}
html[data-theme^=classic] .talklog li.mine{background:var(--k-hover)}
html[data-theme^=classic] :is(li img,td img,#inv img,#tqr){border-radius:0}
html[data-theme^=classic] th{background:var(--k-bg);-webkit-backdrop-filter:none;backdrop-filter:none}
html[data-theme^=classic] :is(th,td){border-bottom:1px solid var(--k-hair);border-right:1px solid var(--k-hair)}
html[data-theme^=classic] td.sec{background:var(--k-hover);color:var(--k-fg)}
html[data-theme^=classic] :focus-visible{outline:1px dotted var(--k-fg);outline-offset:2px}
`
