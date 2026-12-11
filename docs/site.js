// localplace.dev: copy buttons and "your computer" download highlight.
// No tracking, no network requests, nothing stored.
(function () {
  document.querySelectorAll("button.copy").forEach(function (btn) {
    btn.addEventListener("click", function () {
      var text = btn.getAttribute("data-copy");
      var done = function () {
        btn.textContent = "Copied";
        btn.classList.add("done");
        setTimeout(function () { btn.textContent = "Copy"; btn.classList.remove("done"); }, 1600);
      };
      if (navigator.clipboard && window.isSecureContext) {
        navigator.clipboard.writeText(text).then(done, function () {});
      }
    });
  });

  function detect() {
    var ua = navigator.userAgent || "";
    var plat = (navigator.userAgentData && navigator.userAgentData.platform) || navigator.platform || "";
    if (/iPhone|iPad|Android/i.test(ua)) return null; // phones run the page, not the tool
    if (/Win/i.test(plat) || /Windows/i.test(ua)) return /ARM64|aarch64/i.test(ua) ? "windows-arm" : "windows";
    if (/Mac/i.test(plat) || /Macintosh/i.test(ua)) {
      // Browsers don't reliably say Apple Silicon vs Intel; Apple Silicon is the safe default today.
      return "mac-arm";
    }
    if (/Linux/i.test(plat) || /Linux/i.test(ua)) return /aarch64|arm64/i.test(ua + plat) ? "linux-arm" : "linux";
    return null;
  }

  var os = detect();
  if (!os) return;
  var link = document.querySelector('.dl[data-os="' + os + '"]');
  if (!link) return;
  link.classList.add("mine");
  var main = document.getElementById("dl-main");
  var label = { "mac-arm": "Mac", "windows": "Windows", "windows-arm": "Windows", "linux": "Linux", "linux-arm": "Linux" }[os];
  if (main && label) {
    main.textContent = "Download for " + label;
    main.href = link.href;
    var hint = document.getElementById("dl-hint");
    if (hint && os === "mac-arm") {
      hint.innerHTML = 'For Apple Silicon. <a href="#download">Intel Mac, Windows or Linux?</a> · Free and open source';
    }
  }
})();
