// Picks the site's look before the page draws (no flash): "classic" if the
// person chose it with the header switch, the space look otherwise.
try {
  if (localStorage.getItem("lp-theme") === "classic") {
    document.documentElement.dataset.theme = "classic";
    document.documentElement.style.colorScheme = "light";
  }
} catch (e) { /* storage off: the default look */ }
