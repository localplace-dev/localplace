Vendored from github.com/jchv/go-webview2 (MIT, see LICENSE), commit 56598839c808.
Changed for privvy (and copied into localplace): added navigation calls (GoBack, GoForward, Reload, Stop, GetSource,
GetDocumentTitle, GetCanGoBack, GetCanGoForward) on ICoreWebView2 and a WebView()
accessor on Chromium. Everything else is unchanged.

localplace's copy also fails softly: if WebView2 can't start, Embed returns false
(localplace then opens its page in the browser) instead of exiting.
