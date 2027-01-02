(function () {
  try {
    var v = localStorage.getItem('color-scheme');
    if (v !== 'light' && v !== 'dark') {
      var legacy = localStorage.getItem('agysync-theme');
      if (legacy === 'light' || legacy === 'dark') {
        v = legacy;
        localStorage.setItem('color-scheme', v);
        localStorage.removeItem('agysync-theme');
      }
    }
    var meta = document.querySelector('meta[name="color-scheme"]');
    if (meta && (v === 'light' || v === 'dark')) {
      meta.setAttribute('content', v);
    }
  } catch (_) {
    // Ignore storage restrictions.
  }
})();
