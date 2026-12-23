// Sets the chosen theme on <html> before the first paint. A file of its own because the server's
// content policy allows no inline script. Per device; 'system' follows the device.
(function () {
  var KEY = 'me.theme', BAR = { dark: '#111110', light: '#e9e9e8', black: '#000000' }
  var light = matchMedia('(prefers-color-scheme: light)')
  function get() {
    try { var v = localStorage.getItem(KEY); if (BAR[v]) return v } catch (e) { /* private mode */ }
    return 'system'
  }
  function apply(choice) {
    var theme = BAR[choice] ? choice : light.matches ? 'light' : 'dark'
    document.documentElement.setAttribute('data-theme', theme)
    var meta = document.querySelector('meta[name=theme-color]')
    if (meta) meta.setAttribute('content', BAR[theme])
  }
  light.addEventListener('change', function () { apply(get()) })
  window.meTheme = {
    get: get,
    set: function (v) {
      try { localStorage.setItem(KEY, v) } catch (e) { /* private mode */ }
      apply(v)
    },
  }
  apply(get())
})()
