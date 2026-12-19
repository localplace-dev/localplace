// Picks the site's look before the page draws (no flash): "classic" or
// "classic-dark" if the person chose one in the Look menu, space otherwise.
try {
  var t = localStorage.getItem("lp-theme");
  if (t === "classic" || t === "classic-dark") {
    document.documentElement.dataset.theme = t;
    document.documentElement.style.colorScheme = t === "classic" ? "light" : "dark";
  }
} catch (e) { /* storage off: the default look */ }
