// Forwards the OIDC redirect (oidc-callback.html / oidc-silent-redirect.html) to the matching
// web route, keeping the query string. Loaded as an external script so that the CSP does not
// need to allow inline scripts.
;(function () {
  var target = document.currentScript.getAttribute('data-target')

  window.onload = function () {
    const base = document.querySelector('base')
    const path = base
      ? new URL(base.href).pathname.split('/')
      : [...window.location.pathname.split('/').slice(0, -1), 'index.html#']
    const url = new URL([...path, target].filter(Boolean).join('/'), window.location.origin)
    window.location.href = url.href + window.location.search
  }
})()
