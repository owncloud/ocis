// Splash screen, browser support check and runtime bootstrap hook for index.html.
// Loaded as an external classic script so that the CSP does not need to allow inline scripts.
// It has to stay a classic (non-module) script: it must run in old browsers and report a failure
// to load the runtime bundle.

window.runtimeLoaded = function () {}

var loader = document.getElementById('splash-loading')
var browserError = document.getElementById('splash-incompatible')

document.getElementById('splash-force-old-browser').addEventListener('click', forceOldBrowser)

var loaderTimer = setTimeout(function () {
  loader.classList.remove('splash-hide')
}, 500)

function displayError() {
  loader.classList.remove('splash-hide')
  loader.innerHTML = '<h3>Oops. Something went wrong.</h3>'
}

function displayBrowserError() {
  clearTimeout(loaderTimer)
  removeLoadingSpinner()
  browserError.classList.remove('splash-hide')
}

function forceOldBrowser() {
  localStorage.setItem(
    'forceAllowOldBrowser',
    JSON.stringify({ expiry: new Date().getTime() + 30 * 24 * 60 * 60 * 1000 })
  )
  browserError.classList.add('splash-hide')
  init()
}

function removeLoadingSpinner() {
  if (!loader.classList.contains('splash-hide')) {
    loader.classList.add('splash-hide')
  }
}

function init() {
  if (typeof requirejs === 'undefined') {
    displayError()
  } else {
    window.runtimeLoaded = function (runtime) {
      clearTimeout(loaderTimer)
      runtime.bootstrapApp('config.json', removeLoadingSpinner).catch((error) => {
        removeLoadingSpinner()
        runtime.bootstrapErrorApp(error)
      })
    }
  }
}

const splashScript = document.currentScript
const supportedBrowsers = new RegExp(
  splashScript.getAttribute('data-supported-browsers'),
  splashScript.getAttribute('data-supported-browsers-flags')
)
const forceAllowOldBrowser = localStorage.getItem('forceAllowOldBrowser') || false
const validForceAllowOldBrowser =
  forceAllowOldBrowser &&
  JSON.parse(localStorage.getItem('forceAllowOldBrowser')).expiry > new Date().getTime()

if (forceAllowOldBrowser && !validForceAllowOldBrowser)
  localStorage.removeItem('forceAllowOldBrowser')

if (!validForceAllowOldBrowser && !supportedBrowsers.test(navigator.userAgent)) {
  displayBrowserError()
} else {
  init()
}

var scriptTags = document.getElementsByTagName('script')
for (let i = 0; i < scriptTags.length; i++) {
  if (scriptTags[i].src) {
    scriptTags[i].onerror = displayError
  }
}
